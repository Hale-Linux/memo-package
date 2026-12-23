# memo-package

Puts the assistant Memo into the Hale image: the slim build, its user service, its first setup and the
few changes Memo needs to live in an operating system. Memo itself is a separate project (AGPL-3.0);
the changes are kept here as patches.

| Path | What |
|---|---|
| `patches/` | the changes to Memo, in order (`git am`), made against Memo 5.2.0 (`patches/BASE`) |
| `data/setup.json` | the choices of the installer's Memo page |
| `systemd/`, `share/`, `config/` | user units, launcher, icon, first settings |
| `tests/` | a pretend model provider and a pretend system service, and the test that uses them |

## Build

    make build MEMO_SRC=/path/to/memo     # Memo with the patches applied; needs Go, a C compiler and Flutter
    make check
    make install DESTDIR=/path/to/tree PREFIX=/usr

## For the desktop: talking to Memo

Memo runs as `memo.service` in the person's session and speaks HTTP on this computer only. Its address
is in `$XDG_RUNTIME_DIR/memo/address` (one line, `http://127.0.0.1:PORT`); the file is there exactly
while Memo answers. Do not assume a port: a second person who is logged in has another one. Memo
refuses callers that belong to another user.

Is it set up? `/usr/lib/memo/setup status` prints `{"configured":true,"mode":"free","provider":"kilo",
"model":"kilo-auto/free"}` and never starts anything. Not running but set up: start `memo.service`
(user bus); the address appears after about 0.3 s.

| Call | |
|---|---|
| `GET /api/mascot/activity?stream=1` | server-sent events: the state at once and on every change, `{"state","tool_name","action","since"}`. States: `idle`, `thinking`, `generating`, `tool`, `writing`, `speaking`, `waiting` (the person has to answer), `done`. Without `stream=1` one answer. |
| `POST /api/chats/new` `{"activate":false}` | `{"id"}`: a chat for one question; the window keeps showing what it shows. The title comes from the first message. |
| `POST /api/send/stream` `{"message","chat_id"}` | server-sent events, see below. Closing the connection stops the work. |
| `POST /api/agent/permission` `{"request_id","policy"}` | answers a question Memo asks itself: `allow_once`, `allow_session`, `deny_once`. Without an answer it is refused after 60 s. |
| `POST /api/chats/switch` `{"id"}` | the window (`/usr/bin/memo`) then shows this chat. |

Every line of the stream is `data: {"content","thinking","done","error","finish_reason"}`.

* `finish_reason` empty: `content` is the next piece of the answer, `thinking` the next piece of thought.
* `finish_reason` `agent_event`: `content` is JSON, `{"type","request_id","tool","args","result","error","content","step"}`.
  `args` is JSON in a string; for the system tools it holds `action` and `args` as in contract 3.
* anything else in `finish_reason` (`status`, `usage`, `heartbeat`, …): leave it.
* `done` true ends the stream; `error` says why it failed.

Every event that belongs to a step carries `"step":{"id","state","found"}`. The id stays the same from
the first event of a step to its last, also while the same approval is asked for again. States:
`working`, `waiting` (approval or question), `done`, `failed`, `refused`. `found` is one sentence about
what the step brought to light; it arrives a little later than `done`, with the `narration` event.

| `type` | |
|---|---|
| `tool_executing` | a step begins |
| `tool_result`, `tool_error`, `permission_denied` | a step ends |
| `permission_request` | Memo asks itself (`request_id`, `tool`, `args`): see `/api/agent/permission` |
| `narration_delta` | the next piece of what Memo says between two steps |
| `narration` | all of it: the pieces so far were said on the way and are not the answer |
| `final_response` | the answer in one piece, the same text as the pieces |

`/api/events` belongs to Memo's window: reading it takes the entries away from there.
