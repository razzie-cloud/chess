# Chess bot server and engine integration

The private chess bot worker is a separate executable and container built from
this repository. See the [worker verification record](verification.md#maia-3-http-bot--4-december-2026).

## Execution and resource budget

The private worker exposes one application endpoint, `POST /jobs`, and ordinary
GET/HEAD `/healthz` and `/readyz` probes. It needs no database, volume, Redis,
public hostname or browser credentials. One FIFO consumer runs one bot job at a time. Stockfish and Patricia run as
fresh UCI processes; Maia 3 runs as a separate persistent HTTP process bound to
`127.0.0.1:8081` inside the same container. Every UCI search uses `Threads=1`, `Hash=32` MiB, no pondering
and a bounded search time. A fresh UCI process per turn isolates engine state and
crashes; it is killed and reaped before another starts. Maia loads its model once
and computes only when the queue sends a prediction. Its unexpected exit stops
the worker, allowing the container restart policy and durable Chess jobs to recover. Startup performs a real
search with each engine before accepting work. Each subsequent search has a
five-second request deadline, including UCI initialization. Maia startup gets
30 seconds to load before its startup prediction; inference is not interruptible
inside Maia, but its API admits only one prediction, even after a client timeout. Failed searches are retried by Chess.

The local container has a hard **1.25 CPU / 512 MiB** limit and a 32-process/thread
limit. Go uses one processor and a 64 MiB soft memory target; engine process
memory is additional (Maia has one Go processor and a 128 MiB soft memory target) and stays under the container's shared hard limit. The
32 MiB hash leaves room for NNUE networks, board history and the HTTP server.
No pondering or analysis runs between jobs. CPU consumption during ordinary
searches should be near one core. Extra allowance covers startup/HTTP overhead.

`BOT_QUEUE_SIZE` defaults to **8**, valid from 1 to 32, counting running,
validating, queued and callback-delivery jobs together. A full queue returns
`429` with `Retry-After: 5`; it never spawns another engine or grows the queue.
One admission slot bounds simultaneous JSON/PGN validation; competing validations
return `429` with `Retry-After: 1`. HTTP JSON is limited to 300 KiB and the PGN to
256 KiB / 2,048 plies. Request IDs deduplicate work currently held by the worker;
completed IDs are released rather than accumulating an unbounded registry.

| Level | UI label | Stockfish `Skill Level` | Patricia `Skill_Level` | Search budget |
| --- | --- | --- | --- | --- |
| 1 | Easiest | 0 | 1 | 100 ms |
| 2 | Easy | 3 | 2 | 200 ms |
| 3 | Medium | 7 | 4 | 350 ms |
| 4 | Hard | 12 | 8 | 600 ms |
| 5 | Hardest | 20 | 21 (full strength) | 1,000 ms |

Difficulty is relative to the selected engine. These presets make no Elo
promises, and the same label does not promise equal strength between engines.
Stockfish's minimum setting can still be challenging for beginners. Both use
one search thread and 32 MiB hash; Patricia also sets `Move_Overhead=0` because
these are fixed per-move budgets, not a match clock.

### Patricia build and isolated turns

`tools/build-patricia.sh` builds Patricia 5.1 at commit
`f1ee4273c6e6068bd6ec0d53ca91c1c391543f85` with an x86-64-v2 CPU baseline,
matching the amd64 release workflow. The neural networks are embedded in its
binary; no GPU or external download is required at runtime. CI and the image
apply the same reviewed `tools/patricia-stateless.patch`:

- Give each fresh-process turn its skill's mistake allowance. Upstream normally
  carries an accumulated centipawn allowance between turns; restarting on every
  turn resets it and otherwise undermines the weaker skill levels. Our per-turn
  allowance changes that behavior, so upstream's estimated ratings do not apply.
- Increase the history array from 2,000 to 4,096 entries to cover Chess's 2,048
  imported plies, Patricia's history offset and up to 127 search plies.

Hardest uses Patricia's full-strength mode, which bypasses weakened play.
Human playtesting remains necessary to assess beginner suitability. Both engines
are local UCI subprocesses; the same consumer also serializes Maia HTTP jobs.

## Private HTTP contract

Both directions require `Authorization: Bearer <BOT_TOKEN>`. Generate an
independent random token of at least 32 characters; broker tokens and Gateway
identity assertions serve different purposes. Production can mount a Docker
secret through `BOT_TOKEN_FILE`, which takes precedence over `BOT_TOKEN`.
Only trusted services on the internal network should reach either listener.
Use TLS if requests cross an untrusted network. Neither URL is routed by Caddy.

```http
POST /jobs
Content-Type: application/json
Authorization: Bearer <shared bot credential>

{
  "id": "faec4656-e0d3-47d9-8831-47d35267f74a",
  "pgn": "[Result \"*\"]\n\n1. e4 *",
  "engine": "patricia",
  "level": 3,
  "webhook": "http://chess:8082/bot/moves"
}
```

`engine` selects `stockfish`, `patricia` or `maia`; an omitted/empty engine defaults to
Stockfish for older clients. `level` is the relative preset 1–5 in the table,
not a raw engine skill value. Unknown engines or levels return 422 before
queue admission. Deduplication includes engine selection; an omitted engine
and explicit `stockfish` are equivalent. All engines share `BOT_QUEUE_SIZE`
(default 8, range 1–32), including the currently running/callback-delivery job.

The UUID identifies this position revision's job, not a public match capability.
The request's webhook must **exactly** match the worker's operator-configured
`BOT_WEBHOOK_URL`. Arbitrary callback destinations, URL credentials, query
strings and fragments are rejected. Outbound calls use no environment proxy and
never follow redirects, so credentials cannot escape via a redirect.

| Response | Meaning |
| --- | --- |
| `202` | Accepted, or an identical ID/payload is already held; no response body. |
| `400` | Malformed, oversized, unknown-field or trailing JSON. |
| `401` | Missing/incorrect bearer credential. |
| `409` | Held ID reused with different details. |
| `422` | Invalid UUID, engine, difficulty or webhook; invalid or completed-game PGN. |
| `429` | Capacity exhausted or another admission is being validated. |

PGN is parsed and legally replayed before acceptance. Setup/FEN and Chess960
tags are supported. The engine receives the starting FEN and the entire mainline,
preserving repetition context. UCI Chess960 mode is always enabled internally
to match Chess's canonical king-to-rook castling representation, including
orthodox positions. The worker checks its returned move against the legal moves
before delivery. Promotions include their lower-case UCI suffix.

```http
POST /bot/moves
Content-Type: application/json
Authorization: Bearer <shared bot credential>

{"id":"faec4656-e0d3-47d9-8831-47d35267f74a","uci":"e7e5"}
```

The callback has a two-second timeout and up to three immediate attempts. Any
2xx response acknowledges it. Callback failure releases the worker's slot;
Chess's durable retry will resubmit the same job. A crash can discard all worker
RAM state. Delivery is at least once, with an idempotent Chess consumer.

## Durable match integration

An append-only migration adds `matches.bot_level` (zero for existing guest
matches) and `match_bot_jobs`, with at most one current job per match. Creating
or updating an active match queues its next bot turn **inside the same database
transaction**. Bot matches start active immediately, retain a viewing link, and
have no guest playing grant or guest session. The creator can play only their
chosen color. Engine and difficulty are immutable for that match.

A dispatcher in each Chess replica claims a job using a short PostgreSQL
`FOR UPDATE SKIP LOCKED` lease, then performs HTTP outside the transaction. The
30-second lease permits retry after a lost request/response, engine restart or
missing callback. Rejected submissions, including queue-full responses, become
eligible after five seconds. Dispatch is capped at one submission per second per
Chess replica. Worker overload delays bot turns without rolling back human moves.
The durable PostgreSQL backlog is bounded to one row per pending bot turn; the
worker's configured capacity bounds its accepted in-memory work, not the total
number of persisted Chess matches.

The callback lives on Chess's separate private `BOT_PORT` (default 8082), with
only `POST /bot/moves`. The two existing browser hosts do not expose this route.
After authenticating the bot credential, Chess finds the job, locks the match
before the job, checks current revision, status and bot seat, and legally replays
the returned move. A successful callback commits one canonical move with actor
`bot`, updates outcome/revision and removes the job atomically. Repeated,
superseded or deleted job callbacks receive `204` without changing the board.
Illegal moves receive `422`; transient persistence failures receive `503`.
Resignation, completion and deletion cancel outstanding jobs. A concurrent
callback either commits first or observes cancellation. Link management that
changes revision requeues the current bot turn with a new ID.

PostgreSQL remains authoritative across Chess replicas and restarts. No
browser poll or open tab is needed to trigger a bot turn. A bot turn stays
pending during engine outages and resumes on retry; it does not expire or
forfeit the match. Back up the new job table with the ordinary Chess database.

## New-match experience

Normal, Fischer random and custom setup all offer **Guest with a private link**,
**Chess bot - Stockfish**, **Chess bot - Patricia** or **Chess bot - Maia 3**, with a five-step difficulty
slider from Easiest to Hardest, defaulting to **3 · Medium**, and a label showing
the current level. Maia is disabled for Fischer random games. Choosing a bot removes the guest-name requirement, preserves the inactive guest draft, and uses
the selected bot name in Sessions, Archive and match titles. Your White/Black
choice still controls orientation and seat; imported games retain their side to
move. If the bot plays first, creating the match immediately queues its move.
Already completed imports remain archived without a search.

Bot matches omit playing-link controls, show when the bot turn is waiting, and
use the existing state poll to display the response and unlock your next move.
Viewing links, exports, resignation and deletion keep their usual behavior.
Custom-position validation and error rendering retain opponent and difficulty.
Bot choices are disabled when Chess has no `BOT_URL`; existing bot matches remain
readable until the operator re-enables dispatch. See the
[desktop preview](screenshots/setup-bot-light-1440.png) and
[mobile dark preview](screenshots/setup-bot-dark-390.png).

## Run locally

From the parent repository, set a fresh `CHESS_BOT_TOKEN` in the existing ignored
`.env` (generate with `openssl rand -hex 32`), then use:

```sh
docker compose up --build -d chess chess-bot
```

The main Compose file includes the worker and builds `chess/Dockerfile.bot`. It
joins only the private backend network, sets both directions' URLs and token, and
applies the hard CPU/RAM/process limits.
It is also included with the `docker-compose.none.yml` broker-auth override. No host
ports, public routes or new persistence volumes are added. Source changes to the
worker require rebuilding its image; Chess continues using its existing Air setup.

Outside Compose, build `go build -o chess-bot-server ./cmd/chess-bot-server`,
install Stockfish and build Patricia with `bash tools/build-patricia.sh /tmp/patricia`.
Build the pinned Maia executable and download its 5M model too, then set
`MAIA_PATH` and `MAIA_MODEL` to their local paths (see below).
Set `STOCKFISH_PATH` and `PATRICIA_PATH` when different from the defaults
`/usr/games/stockfish` and `/usr/games/patricia`. Worker configuration is `SERVICE_PORT`, `BOT_TOKEN` or
`BOT_TOKEN_FILE`, `BOT_WEBHOOK_URL`, and optional `BOT_QUEUE_SIZE`.
Chess needs `BOT_URL` (full `/jobs` URL), the same `BOT_WEBHOOK_URL` and credential,
and optional `BOT_PORT`. Existing Chess database/Gateway settings still apply.

For Swarm, the production `infra/docker-stack.yml` includes a private worker
with one replica, stop-first updates and hard 1.25 CPU / 512 MiB limits. The Chess
release workflow publishes `ghcr.io/razzie-cloud/chess-bot` from
`Dockerfile.bot` beside the ordinary Chess image, using the same `CHESS_IMAGE_TAG`.
Both images must be published before selecting that release; the deploy helper
pulls both in preflight. Parent tag selection continues using Chess's shared tag.

The deploy helper automatically creates the external `chess_bot_token` Docker
secret if missing and preserves existing values, independently of broker auth
mode. It mounts the secret into both containers as UID/GID 10001, mode 0400;
`BOT_TOKEN_FILE` reads it without putting credentials in the environment or stack
output. Production does not need the local `CHESS_BOT_TOKEN` setting in `.env`.
`CHESS_BOT_QUEUE_SIZE` is exported through infra's Makefile. The private URLs are
`http://chess-bot:8080/jobs` and `http://chess:8082/bot/moves`; neither endpoint is
published through Caddy. Both Chess replicas coordinate dispatch and callbacks
through PostgreSQL, and worker readiness participates in deployment acceptance.
See infra's `docs/operations.md#chess-bot-worker` for release and secret
lifecycle details.

The Debian Stockfish package includes its NNUE data and GPL notices. The worker
image includes those notices and the matching Chess dependency licenses. If
distributing the built image, provide corresponding Stockfish source under its
GPL terms; Debian's matching source package identifies the engine source.

## Maia 3 HTTP engine

The worker builds the independent AGPL-3.0 `razzie/maia3-go` executable at
`ceee5232c11f2e7058aae315fb9c50e5ad21ad00`. There is no Maia Go import in
Chess or the worker. Only the public JSON `/predict` interface crosses the
process boundary. The service is loopback-only, receives no bot credential,
and has no published port or proxy route. No additional Compose/Swarm service
or volume is needed.

The image build downloads the official 5M checkpoint at Hugging Face revision
`b6559de2398d7140b985f28fd2c19fb5e47ddabe`, verified by upstream's pinned SHA-256
`ba14208b2992d85502f5fb501934abf6aaaeb355e9f3fdf90e326911f562524f`.
The model is included at `/usr/share/maia3/maia3-5m.pt`; startup is offline.
The model card points to CSSLab/maia3 for code/weights licensing; its CC BY 4.0
statement concerns the paper. Do not describe the weights as CC BY on that basis.

Maia accepts the current FEN and up to seven previous FENs in chronological
order. The worker samples the returned policy probabilities and checks every
candidate with Chess's legal-move rules. Standard castling is converted back to
Chess's canonical king-to-rook UCI. Maia supports standard chess and ordinary
custom positions; Fischer random is disabled in setup and rejected by both
creation validation and worker admission, including imported Chess960 positions.

| Level | Label | Maia `elo_self` and `elo_opponent` |
| --- | --- | --- |
| 1 | Easiest | 600 |
| 2 | Easy | 1000 |
| 3 | Medium | 1400 |
| 4 | Hard | 1800 |
| 5 | Hardest | 2200 |

Both inputs use the selected preset; no human rating is inferred or stored.
These are conditioning values, not measured bot strengths. Maia uses policy
inference rather than timed tree search, so UCI search budgets do not apply.

For native worker development, `MAIA_PATH` defaults to `/usr/local/bin/maia3`
and `MAIA_MODEL` to `/usr/share/maia3/maia3-5m.pt`. The worker starts and supervises
that executable itself. `SERVICE_PORT=8081` is reserved for its private API.
For real HTTP and browser integration tests, run `maia3 serve` on a disposable
loopback port and set `MAIA_TEST_URL=http://127.0.0.1:<port>/predict`.

Selecting Maia in game setup reveals a link to its exact public source revision. The bot image
retains AGPL and dependency notices plus a source archive with vendored Go
dependencies under `/usr/share/licenses/maia3/`. Preserve those notices/source
when redistributing, and update the source link and build pin together if Maia changes.
This keeps first-party MIT code and the independent AGPL component separately
identified; it is not a claim that process isolation guarantees a legal outcome.

Migration 00007 adds `maia` to the stored engine constraints without changing
existing opponents. Release the updated bot and Chess images together before
enabling Maia games; older workers reject their jobs. Rollback of the migration
refuses while Maia matches or jobs exist rather than changing opponents.

## Upgrade from the Stockfish-only worker

Publish the app and `chess-bot` companion image under the same new release tag.
Migration 00004 gives existing matches and pending jobs `stockfish` without
changing their saved levels. Missing engine fields from older clients also
mean Stockfish. Old creation receipts using Beginner/Expert names remain valid.

Stop all old Chess HTTP processes/dispatchers before enabling the new UI;
old dispatchers do not transmit the persisted engine selection. Deploy the new
worker and app together, then verify all engines before resuming play. The
service/image/executable are now `chess-bot`, `ghcr.io/razzie-cloud/chess-bot` and `chess-bot-server`.
Swarm deployment does not prune the obsolete `<stack>_stockfish` service; remove
it explicitly after rollout. Local Compose may likewise retain the old service
container. Preserve the existing `chess_bot_token` secret and PostgreSQL data.
