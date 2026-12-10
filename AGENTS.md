# Chess development

This independent Go 1.27 module is `github.com/razzie-cloud/chess`. Keep its
source here, coordination in the parent, and Swarm configuration in `infra`.
See `docs/reference.md` for service behavior and `docs/verification.md` for
validation evidence.

PostgreSQL is authoritative for matches, grants, guest sessions, puzzle
definitions, completed progress and pending bot jobs. Puzzle play is stateless: replay every
submitted decision from the immutable proof and verify the complete board set;
never trust client FENs, completion flags or omitted defenses. No Redis, game
registry, sticky sessions or puzzle runtime solver. Bot matches dispatch durable
PostgreSQL jobs to the separate bounded `cmd/chess-bot-server` worker. Read
`docs/bots.md` before changing bot jobs, callbacks or
resource limits. Engine choice is persisted on matches/jobs; old records default
to Stockfish. All three engines share one FIFO and the same resource limits. Patricia
uses the pinned build script and documented per-turn/history patch. Maia 3 is
a separately built AGPL HTTP process on container loopback, with the 5M model
bundled at build time; keep its Dockerfile source pin, UI source link and notices
aligned. Do not import its Go packages. Maia supports standard chess only.
Keep callbacks on their private listener and validate revision,
seat and legality under the match lock. Bot matches must never gain guest grants.
Use pgx/database/sql, go-rel and append-only Goose migrations. Lock a match before
its grants/session/receipts. Puzzle completion uses a monotonic owner-scoped bit
upsert; do not create new puzzle attempts or store partial progress.
Use one transaction connection, including with a one-connection pool.

Protected routes require current signed Gateway identity, never unsigned UUID or
role headers. Keep broker discovery and Gateway verifier source/tests synchronized
with Files/Notes. Public routes accept only guest sessions or separate viewing
capabilities and never forwarded identity. Both hosts serve public embedded
GET/HEAD `/static/*` files after exact host validation. Validate exact configured host and
POST Origin, bound request bodies and never log tokens, URLs or backend errors.

Matches never expire automatically. Only their creator can delete them. Retain
creation tombstones after deletion; grants, moves and presence must cascade.
Guest authorization rechecks current generation and expiry on every operation.
The unreleased collection has 206 calculated mate-in-two puzzles at consecutive
slots 0–205; original indices remain in provenance. Import calculates shortest
mate length before publication applies the three-board limit. After release,
puzzle slots and published definitions are immutable; a content correction needs
a new collection edition. Completion bits only change from zero to one in SQL.

Frontend uses escaped embedded Go templates, local HTMX/PicoCSS/chessboard.js and
external scripts under CSP. Keep a board, menu and promotion dialog mounted across
state updates, reject stale revisions and retain drafts on errors. Public shells
omit signed-in account identity; authorized guest play shows the invited name and
a Guest badge, while viewers remain anonymous. Signed-in account CSS follows the identical platform copy.

Run `gofmt`, `go build ./...`, `go vet ./...`, `go test ./...` and
`go test -race ./...`. PostgreSQL integration tests require disposable loopback
`TEST_DATABASE_URL` and isolated random schemas. Never use production databases
or Docker contexts. Verify prepared seeds with `go run ./cmd/puzzleprep verify
-input internal/db/seeds/puzzles.json`; compilation must reproduce committed data.
Inspect desktop/mobile and both themes with production CSP.

Do not create/push a remote, publish images or deploy unless explicitly authorized.

## Localization

Every UI change must include English source messages and Hungarian catalog entries,
including accessible labels, configured cards, browser copy and errors. Keep machine
identifiers and user content literal. Catalog files are BCP 47 tags; adding a catalog
registers its language automatically. Keep all catalogs' source keys and placeholders
in sync. Run the module tests (including translation coverage) and the parent's
`make test-localization`; inspect both languages/themes at mobile/tablet/desktop.
