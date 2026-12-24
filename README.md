# memo-package

Puts the assistant Memo into the Hale image: the slim build, its user service, its first setup and the
few changes Memo needs to live in an operating system. Memo itself is a separate project (AGPL-3.0);
the changes are kept here as patches.

| Path | What |
|---|---|
| `patches/` | the changes to Memo, in order, made for the version in `patches/BASE` |
| `data/setup.json` | the choices of the installer's Memo page: texts, links, models with their sizes |
| `systemd/`, `share/`, `config/` | user units, launcher, icon, first settings |
| `tests/` | a pretend model provider and a pretend system service, and the tests that start the packaged Memo against them |

## Build

    make build                 # fetches Memo and applies the patches; needs Go, a C compiler, GTK 3 and Flutter
    make check                 # starts the Memo that was built; no root, no network, no other Memo running
    make install DESTDIR=/path/to/tree PREFIX=/usr

`make build MEMO_SRC=/path/to/memo` takes a folder with the changes in it instead, `make patches
MEMO_SRC=/path/to/memo` writes its commits back to `patches/`. `MEMO_ROOT=/path/to/tree make check` tests
an installed tree.

## In the image

`/usr/lib/memo` is read-only; everything of a person is in `~/.memo`. `memo.timer` starts `memo.service` 15
seconds after login, for people who have set Memo up; the image enables it. While its window is closed,
Memo shows reminders and finished routines on the desktop itself. The file `updated-by-system` tells Memo
that it is a part of the system: it does not update itself and reports nothing about its use.

Not in the image, fetched by Memo when somebody wants it: engine and models for this computer (the engine
needs `openssl3-libs`), speech, browser control. A model is loaded with the first question, not at login,
and let go after a quarter of an hour without one.

`/usr/lib/memo/setup` sets Memo up before its first start, as the person it is for:

    echo '{"mode":"free"}' | /usr/lib/memo/setup            # or key, local, later
    /usr/lib/memo/setup check  < choice.json                # tries the same and saves nothing
    /usr/lib/memo/setup status                              # is it set up, and how

It reads `{"mode","provider","api_key","model"}`; provider and model are ids from `setup.json`. An empty
model means the largest one that suits this computer: `memory_mb` is what it needs to run at all,
`graphics_mb` the graphics card that makes it quick enough. It answers with
`{"ok","configured","mode","provider","model","key_checked","problem":{"code","tr","en"}}` and ends with 0
when it is done, 1 when not (the problem says why), 2 when the input is unusable. With `ok` and the
problem `network` the key was saved without having been tried; `too_small` means that no model of the list
runs on this computer.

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
`memo gui --chat ID`, also when it is open already; hand over `XDG_ACTIVATION_TOKEN`.

| Call | |
|---|---|
| `GET /api/mascot/activity?stream=1` | server-sent events: the state at once and on every change, `{"state","tool_name","action","since"}`. States: `idle`, `thinking`, `generating`, `tool`, `writing`, `speaking`, `waiting` (for the person), `done`. Without `stream=1` one answer. |
| `POST /api/chats/new` `{"activate":false}` | `{"id"}`: a chat for one question; the window keeps showing what it shows. The title comes from the first message. |
| `POST /api/send/stream` `{"message","chat_id"}` | server-sent events, see below. Closing the connection does not stop the work. |
| `POST /api/chats/stop` `{"chat_id"}` | stops it: `{"stopped"}` |
| `POST /api/agent/permission` `{"request_id","policy"}` | answers a question Memo asks itself: `allow_once`, `allow_session`, `deny_once` |

Every line of the stream is `data: {"content","thinking","done","error","finish_reason"}`.

* `finish_reason` empty: `content` is the next piece of the answer, `thinking` the next piece of thought.
* `finish_reason` `agent_event`: `content` is JSON, `{"type","tool","args","result","error","content","step"}`.
  `args` is an object; for the system tools it holds `action` and the arguments of contract 3 side by side.
* anything else in `finish_reason` (`status`, `usage`, `heartbeat`, …): leave it.
* `done` true ends the stream; `error` says why it failed, in words for the person.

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

`/api/events` belongs to Memo's window: reading it takes the entries away from there.
