# memo-package

Puts the assistant Memo into the Hale image: the slim build, its user service, its first setup and the
few changes Memo needs to live in an operating system. Memo itself is a separate project (AGPL-3.0);
the changes are kept here as patches.

| Path | What |
|---|---|
| `patches/` | the changes to Memo, in order, made for the version in `patches/BASE`; `patches/tests/` those to its tests |
| `data/setup.json` | the choices of the installer's Memo page: texts, links, models with their sizes |
| `systemd/`, `share/`, `config/` | user units, launcher, icon, first settings |
| `tests/` | a pretend model provider and a pretend system service, and the tests that start the packaged Memo against them |

## Build

    make build                 # fetches Memo and applies the patches; needs Go, a C compiler, GTK 3 and Flutter
    make check                 # starts the Memo that was built; no root, no network, no other Memo running
    make install DESTDIR=/path/to/tree PREFIX=/usr

`make build MEMO_SRC=/path/to/memo` takes a folder with the changes in it instead. `MEMO_ROOT=/path/to/tree
make check` tests an installed tree.

### The changes to Memo

They are worked on as commits on the branch `main` of a copy of Memo that serves nothing else and is never
pushed. This makes one:

    git clone https://github.com/BugraAkdemir/memo.git ../memo-hale
    read -r _ commit <patches/BASE
    git -C ../memo-hale checkout -B main "$commit"
    git -C ../memo-hale am --3way "$PWD"/patches/*.patch "$PWD"/patches/tests/*.patch

`make patches MEMO_SRC=../memo-hale` writes the commits back. What they change in Memo's tests goes to
`patches/tests/`: nobody needs it to build Memo, so a test that no longer fits cannot stop a release. Changes
to Memo's documents are left out, except below `internal/`, where they are a part of the program. The sender is
always the project.

**A newer Memo:** a release of Hale takes the newest tag of Memo like `v5.3.1` and puts `patches/*.patch` on it.
As long as they fit there is nothing to do here. When one does not, `make newer-memo MEMO_SRC=../memo-hale` moves
the changes to that tag and writes `patches/` and `patches/BASE` anew. It stops at a change that no longer fits:
solve it in the copy, `git rebase --continue`, and run it again. Then `make build check`.

**To keep them fitting**, change as few of Memo's own lines as possible; each one can collide with the next Memo.
New things go into files of their own, the words of the window into `frontend/lib/core/l10n_system.dart`, imports into
a declaration of their own below those of Memo. Do not indent, sort or reword what is Memo's.

## In the image

`/usr/lib/memo` is read-only; everything of a person is in `~/.memo`. `memo.timer` starts `memo.service` 15
seconds after login, for people who have set Memo up; the image enables it. While its window is closed,
Memo shows reminders and finished routines on the desktop itself. The file `updated-by-system` tells Memo
that it is a part of the system: it does not update itself and reports nothing about its use.

Not in the image: the engine for models on this computer and for speech, see [The engine](#the-engine), the
models themselves and browser control. A model is loaded with the first question, not at login,
and let go after a quarter of an hour without one.

`/usr/lib/memo/setup` sets Memo up before its first start, as the person it is for:

    echo '{"mode":"free"}' | /usr/lib/memo/setup            # or key, subscription, local, agents, later
    /usr/lib/memo/setup check  < choice.json                # tries the same and saves nothing
    /usr/lib/memo/setup status                              # is it set up, and how

It reads `{"mode","provider","api_key","model","service","agents","state"}`; provider, model, service and
agents are ids from `setup.json`. `agents` is allowed with every mode. An empty
model means the largest one that suits this computer: `memory_mb` is what it needs to run at all,
`graphics_mb` the graphics card that makes it quick enough. The list of an old installation medium may still have an
id that this Memo no longer knows. That counts as not asked for, and the rest of the choice stays: a model is chosen
for the computer, the key tells its provider, the agent is left out, and after a subscription that is gone the welcome
asks again. It answers with
`{"ok","configured","mode","provider","model","key_checked","problem":{"code","tr","en"}}` and ends with 0
when it is done, 1 when not (the problem says why), 2 when the input is unusable. With `ok` and the
problem `network` the key was saved without having been tried; `too_small` means that no model of the list
runs on this computer.

* **subscription**: with `state` (below) the person is signed in. Without it the answer is `ok` with
  `"pending":"sign_in"`, and Memo opens its welcome once after the first login, which begins with the sign-in.
  A service with an `agent` works through its maker's own program. The choice alone does not fetch it: the
  welcome says so first, and its button brings it.
* **agents**: no model, no account. Memo runs when an agent needs it and answers no questions itself; that
  is why `status` says `"configured":false,"mode":"agents"`. At least one agent has to be named.

### Signing in while installing

    /usr/lib/memo/setup login --service codex --state /run/hale/memo-sign-in

prints one JSON object per line, first `{"event":"open","url","code","paste","expires"}`, then
`{"event":"done","account"}` or `{"event":"failed","text":{"tr","en"}}`. The person opens `url` on another
device and types `code` there; `code` is null when there is none, `expires` is when it ends (RFC 3339).
With `paste` true one line is read from stdin: what the page showed. Only services with
`"during_install": true` in `setup.json` work here. SIGTERM gives up and leaves nothing behind; the exit
code is 0 after `done`, 1 after `failed`, 2 for a wrong call.

The folder has to be in memory. After `done` it holds one file, `sign-in.json`, mode 0600. Its content, a
JSON object, goes into the choice as `state`, and is as secret as a password.

`make install-medium DESTDIR=… PREFIX=/usr` installs only what this and `setup engine` need, for the
installation medium.

### The engine

    /usr/lib/memo/setup engine --data TARGET/var/lib/memo

fetches the engine for models on this computer and for speech (llama.cpp and whisper.cpp) from Memo's own
server, as root, on the medium or in the installed system. `TARGET` is the root of the installed system and
the path has to be absolute. It is about 500 MB to download and needs three times as much free space for a
moment. The signature of the manifest and the checksum of the archive are checked before anything is unpacked.
The files end up in `components/binaries/linux/cpu` below the folder, readable for everybody; every Memo of
the computer uses them from `/var/lib/memo`. One JSON object per line:

    {"event":"progress","step":"downloading","percent":40,"done":198000000,"total":496000000}
    {"event":"progress","step":"unpacking"}
    {"event":"done","version":"b12359","already":true}        # already: it was there, nothing was fetched
    {"event":"failed","code":"offline","text":{"tr","en"}}    # or disk_full, unavailable, stopped, failed

The exit code is 0 after `done`, 1 after `failed`, 2 for a wrong call. SIGTERM ends it. What was downloaded
until then stays, and the next call goes on from there. It says nothing for a while at the start (the manifest)
and while it unpacks. **A failure is no reason to stop an installation:** a Memo without an engine fetches it by
itself in the home folder of the person: at once when a model on this computer was chosen, otherwise ten
minutes after its start, not over a metered connection and not with less than 8 GB free. Its window shows how
far that is. Do not wait for it when the person is ready to restart either.

The engine needs `libgomp`, `libstdc++`, `openssl3-libs` and `vulkan-loader` in the image.

## The welcome

The first time Memo's window opens it covers itself with a short welcome: how Memo should think, the sign-in or
the key, what it does alone and what it asks for, a first question. It starts where `setup` ended: with the
sign-in when that is still to be done, with what Memo may do when everything is there, with the choice after
`later`. It never comes again after its end or `Later`; the settings of Memo bring it back. The words of the
choices are those of `setup.json`. `memo gui --page welcome` opens it while it is still to come, `memo gui --page
subscriptions` the page of the settings. Opening a chat with `memo gui --chat ID` puts it off.

## A newer Memo without a new image

**Not in use.** The published images have neither the key nor the address for it. Their Memo comes with the image,
and a newer one reaches people as an update of Hale. This is how it works for whoever provides both:

`/usr/libexec/hale/hale-memo-update [--root DIR] [--source URL]` fetches the newest Memo, as root. It reads
`URL` (a small manifest) and `URL.sig`, checks the signature against `/usr/share/pki/hale/memo.pub` below
the root, and unpacks into `/var/lib/hale/memo/VERSION`. It prints one JSON object per line:

    {"state":"start|progress|done|kept","version","bytes","total","reason","text":{"tr","en"}}

`done`: a newer Memo is there. `kept`: the one that is there stays, and `reason` says why: `no_key`,
`no_source`, `offline`, `no_manifest`, `newest`, `older_hale`, `bad_signature`, `bad_archive`, `no_space`,
`does_not_start`. Both end with 0; 1 means that it could not work at all.

At the start of the computer `hale-memo.service` lays the newest good version over `/usr/lib/memo`, so every
path stays what it was, and the system service recognises Memo as before. A version that does not start is
given up for the one before it, in the end for the one of the image. `hale-memo-update.timer` looks once a
day; what it fetches is used from the next start of the computer. An image that uses this has to enable both.

The address of the manifest is given when the package is built (`make build MEMO_UPDATES=https://…`, `{arch}`
in it stands for amd64 or arm64); a package built without it reports `no_source`, an image without the key `no_key`.

    make release KEY=memo.key URL=https://example.org/memo OUT=folder

makes archive, manifest and signature of what `make build` built; nothing is uploaded. A key is made with
`openssl genpkey -algorithm ed25519 -out memo.key`, its public half for the image with `openssl pkey -in
memo.key -pubout -out memo.pub`.

## Agents

`memo-agents.timer` looks every minute while somebody is logged in: it fetches the agents chosen in the setup
from their makers' own installers, and connects each agent that turns up to Memo, with all of its tools, once.
They read and write Memo's memory too; what acts for the person, like sending a mail, is asked for each time.
Whoever disconnects one (`memo mcp uninstall NAME`) is not contradicted. The image enables it like `memo.timer`.
What an agent that the person started asks of the computer itself goes from its own process to the system
service, never from Memo.

### Other assistants in Memo's chats

A chat can be answered by Claude or Codex in the place of Memo. (OpenCode cannot work confined, because it
talks to a server of its own on a changing port; it is not offered here, only connected to Memo as above.) Memo starts the program for every
answer and connects it to its own tools for just that long, however the program was installed. It has none
only when the person disconnected it or turned the connections off.

Such a program runs **confined** (`internal/confine`), and none is started where that is not possible. The
image needs **`bubblewrap`** for it, and the kernel Landlock with scopes (6.12 or newer). It sees `/usr`,
`/etc`, a home of its own (`~/.memo/data/assistants/ID/home`) and what the person attached to the message. Not
there: the person's files, Memo's data and keys, `/run` with the message buses, the service manager and
haled, `/var`. It gains no rights and has its own process namespace; TCP leads to the ports 443, 80 and 53,
to a proxy that is set, and to the address in `ANTHROPIC_BASE_URL` or `OPENAI_BASE_URL`. The kernel's key
ring, abstract sockets, MPTCP and io_uring are closed. `internal/confine` has a test with a program that tries
each way out.

* The sign-in is copied in and, when the program renews it, back out, checked. Hooks, settings and servers
  that the program writes stay inside: the person's own terminal would run them unconfined.
* In a chat without a folder it has no shell. In one with a folder it works in that folder only, which may not
  be the home folder or a hidden one, and `.git/hooks` and `.git/config` are for reading.
* Its system tools go through Memo, which names the assistant to haled (`assistant` in the request). A free
  command is asked for in the chat first.
* A model on this computer that listens on another port cannot be reached from inside.

### Only who was chosen

What a person writes goes to a company only when they chose it for that. Nobody stands in: without a model of its
own Memo answers with a sentence that offers to add one or to start a chat with Claude or Codex, and nothing is
sent. Signing in to Claude is no such choice. Choosing the Claude subscription in the welcome is one: Memo is
then called `Memo (Claude)` in the list of assistants, and its chats say `claude-code`. A subscription that ends
or is signed out of is not replaced by one of another company, for pictures neither. A chat with Claude or
Codex gets its title from its first words, and these assistants have no tool that asks another model.

Under subscription ChatGPT stands first and is the one that is chosen beforehand: it works inside Memo. Claude
works only through Claude Code. That program is installed, and its sign-in opened, after the person has chosen
Claude and pressed the button that names it; where it is there already it can be chosen, and answers nothing by
itself. Whoever gives up the sign-in while the program is still being fetched stops that too: its installer is
ended with everything it started, and what it had written so far goes. The same page leads to a key for Claude,
for which nothing is installed. To take Claude out of the welcome, remove its entry from `services` in
`setup.json`. An account for Claude that somebody signed in to by hand in CLIProxyAPI is neither read nor used,
and the page of the subscriptions says so.

The models of Claude in the model selector and in `/model` are those that the installed Claude Code names. A
choice holds for the chat and for the next ones with Claude.

Several companies can see a message only through a setting that says so: Auto Route, Orchestra, a task list
with `provider: automatic`, a model for pictures, for decisions or for speech.

## For the desktop: talking to Memo

Memo speaks HTTP on this computer only. Its address is in `$XDG_RUNTIME_DIR/memo/address` (one line,
`http://127.0.0.1:PORT`); the file is there exactly while Memo answers. Do not assume a port: a second
person who is logged in has another one.

Every request carries `Authorization: Bearer KEY`, or the answer is 401. The key is the content of
`$XDG_RUNTIME_DIR/memo/token`: 64 hexadecimal digits, readable for the person only, new at every start of
Memo and there before the address. Read the file for each new connection, and once more after a 401.
Programs in a sandbox and web pages can reach the address, but not the file. Memo's window, `memo` in a
terminal, `memo mcp` and the setup do this by themselves. Two paths take a key that the person made for
one other program instead: `/v1/` that of the gateway, `/mcp` that of a connected agent.

Not running, but `setup status` says `configured`: start `memo.service` on the user bus; it is ready when
the job is done (about half a second). To show Memo's window run `memo gui`, for a certain chat
`memo gui --chat ID`, for the place where another assistant is installed or signed in to
`memo gui --assistant ID`, also when it is open already; hand over `XDG_ACTIVATION_TOKEN`.

| Call | |
|---|---|
| `GET /api/mascot/activity?stream=1` | server-sent events: the state at once and on every change, `{"state","tool_name","action","since","chats","assistants","chat","assistant"}`. States: `idle`, `thinking`, `generating`, `tool`, `writing`, `speaking`, `waiting` (for the person), `done`. `chats` is another number after a chat was deleted or got another name: read the list again. `assistants` is the same for `GET /api/assistants`. `chat` and `assistant` say whose step it is, empty when that is not known. Without `stream=1` one answer. |
| `GET /api/assistants` | `[{"id","name","state"}]`: `memo` first, then `claude-code`, `codex`; `ready`, `sign-in` or `missing`. `memo` is `sign-in` while Memo has no model that the person chose; a chat of Memo's then ends with `assistant_not_ready`. Read from files, no program starts. Only Memo is in it where the others cannot be confined. |
| `POST /api/chats/new` `{"activate":false,"assistant":"codex"}` | `{"id"}`: a chat for one question; the window keeps showing what it shows. The title comes from the first message. Without `assistant` Memo answers. A chat keeps its assistant. 400 `{"error","error_code":"assistant_unknown"}`, 409 `{"error","error_code":"assistant_not_ready"}`; no chat is made then. |
| `GET /api/chats` | `[{"id","title","updated_at","updated_ms","msg_count","assistant"}]`, `updated_ms` in milliseconds since 1970. A chat in which nothing was said is not in it (`?empty=1` lists those too). They go away by themselves. |
| `GET /api/messages?chat_id=ID` | the messages. A picture is in `image_path`, further ones of the same message in `more_images`; `GET /api/image?path=` answers `{"data":"data:…"}`. |
| `POST /api/send/stream` `{"message","chat_id"}` | server-sent events, see below. Closing the connection does not stop the work. |
| `POST /api/send_file/stream` multipart | the same with files: `chat_id`, `message` and **up to 4 parts that are all called `file`**, all of them pictures when there is more than one, 20 MB each. Memo tells `design_palette` where they are, with the number of the picture in `picture`. |
| `POST /api/chats/stop` `{"chat_id"}` | stops it: `{"stopped"}` |
| `POST /api/chats/delete` `{"id"}` | deletes the chat and Memo's copies of its pictures and files for good, and stops what is being done in it. With `"forget_memories":true` also what Memo learned in it; without it that stays. |
| `POST /api/agent/permission` `{"request_id","policy"}` | answers a question Memo asks itself: `allow_once`, `allow_session`, `deny_once` |

Every line of the stream is `data: {"content","thinking","done","error","finish_reason"}`.

* `finish_reason` empty: `content` is the next piece of the answer, `thinking` the next piece of thought.
* `finish_reason` `agent_event`: `content` is JSON, `{"type","tool","args","result","error","content","step"}`.
  `args` is an object; for the system tools it holds `action` and the arguments of contract 3 side by side.
* anything else in `finish_reason` (`status`, `usage`, `heartbeat`, …): leave it.
* `done` true ends the stream; `error` says why it failed, in words for the person. `error_code`
  `assistant_not_ready`: the assistant of this chat has to be installed or signed in to, or Memo has no model. No other one answers instead.
* The other assistants send the same events, are stopped the same way and ask with the same
  `permission_request`. Pictures reach both.

Every event that belongs to a step carries `"step":{"id","state","found"}`. The id stays the same from
the first event of a step to its last, also while the same approval is asked for again. States:
`working`, `waiting` (approval or question), `done`, `failed`, `refused`. `found` is one sentence about
what the step brought to light; it arrives a little later than `done`, with the `narration` event. An
event without a step (loading tools) is nothing a person needs to see.

| `type` | |
|---|---|
| `tool_executing` | a step begins |
| `tool_result`, `tool_error`, `permission_denied` | a step ends, or goes on `waiting` for the approval screen |
| `permission_request` | Memo asks itself: `request_id`, `cwd`, `risk`, `risk_detail`; refused without an answer within `wait_secs` |
| `narration_delta` | the next piece of what Memo says between two steps |
| `narration` | all of it: the pieces so far were said on the way and are not the answer |
| `final_response` | the answer in one piece, the same text as the pieces |
| `file_changes` | the files this turn changed |

The design of the desktop (contract 8) goes through the tool `sys_kde_control` like every other setting. The
schema is read from `hale-design schema` when it is needed, by the action `design_help`, which Memo answers
itself. Memo sends `design_reset` without fields only with `confirmed` `yes`, after the person has said yes in a
message of their own.

`/api/events` belongs to Memo's window: reading it takes the entries away from there.

## Licence

AGPL-3.0-or-later, see `LICENSE`.
