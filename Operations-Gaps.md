# Operations Gaps

Found in a review of the codebase. Not yet fixed. Each item lists the problem, why it
matters, and a suggested fix. Most of the operational ones fit naturally alongside M3.

## Operational gaps

### 1. No server timeouts, graceful shutdown, or request body limits — FIXED

Fixed in `cmd/server/main.go`, `internal/middleware/body_limit.go` and
`internal/handler/response.go`. The original description is kept below for reference.
The DB pool is now capped too (3 open, 2 idle, 30 minute lifetime; see `main.go`), and
migrations run on a connection of their own, because golang-migrate keeps one connection
checked out until closed and closing it also closes the `*sql.DB` it was given.

- **Where:** `cmd/server/main.go` (`http.ListenAndServe`), all handlers that call
  `json.NewDecoder(r.Body).Decode`.
- **Problem:**
  - `http.ListenAndServe` uses a server with no `ReadHeaderTimeout`, `ReadTimeout`,
    `WriteTimeout` or `IdleTimeout`, so a slow or stalled client can hold a connection
    open indefinitely.
  - There is no signal handling and no `srv.Shutdown`. A `docker compose stop` kills
    in-flight requests and the DB pool is never closed cleanly.
  - Request bodies are read without `http.MaxBytesReader`, so an oversized body is read
    in full.
- **Fix:** build an explicit `http.Server` with timeouts; run it in a goroutine and shut
  it down on `SIGINT`/`SIGTERM` with a deadline; wrap `r.Body` in `http.MaxBytesReader`
  (a shared helper, or middleware). Consider `db.SetMaxOpenConns` / `SetConnMaxLifetime`
  at the same time.

### 2. Mixed logging: handlers bypass structured logging — FIXED

Fixed by the `logError` helper in `internal/handler/response.go`, which every handler now
uses instead of `log.Printf`. It logs via `slog` with the request ID from
`middleware.RequestIDFromContext`, so the reference the UI shows on a 500 finds the error
line. The output is now JSON too (`main.go` sets the JSON handler and no `log.*` calls
remain), and Alloy parses it into Loki. Checked end to end: a forced 500's `X-Request-Id`
finds both its request line and its error line in Loki.
The original description is kept below.

- **Where:** `log.Printf` in `internal/handler/*.go` and `cmd/server/main.go`; `slog` in
  `internal/middleware/logging.go`.
- **Problem:** the request log line is structured and carries `request_id`, but handler
  errors are plain text with no request ID. The Loki correlation by `request_id` planned
  in `Phase_3.MD` therefore misses exactly the lines you most want to correlate (the
  errors).
- **Fix:** move to `slog` everywhere, and log handler errors with the request ID from
  `middleware.RequestIDFromContext(r.Context())` (or a logger stored in the context).
  Switch the output to the JSON handler so Alloy can parse fields. Best done together
  with the `context.Context` plumbing in M3 checkpoint 3.

### 3. Unpinned images and root container user

- **Where:** `docker-compose.yml`, `dockerfile`.
- **Problem:**
  - `latest` tags on Prometheus, Grafana, Loki, Alloy and `alpine:latest` make builds
    non-reproducible: a `docker compose pull` can change behaviour or break configs.
  - The app container runs as root.
- **Fix:** pin exact image versions; add a non-root `USER` to the runtime stage of the
  `dockerfile`.
- **Done since:** the `dockerfile` now has `COPY web /web` and `main.go` serves it, and a
  `.dockerignore` keeps `.env`, `.git` and the docs out of the build context. Tempo (3.0.4)
  and Loki (3.7.7) are pinned; Prometheus, Grafana and Alloy still use `latest`.

### 4. Ports published on all interfaces

- **Where:** `docker-compose.yml` (`5432`, `9090`, `3000`, `3100`, `12345`, `8080`).
- **Problem:** fine for local development, but every published port binds `0.0.0.0`.
  Postgres in particular is reachable from the network with only the `.env` password
  protecting it, and Grafana's default admin credentials apply unless changed. Alloy also
  runs as root with the Docker socket mounted.
- **Fix:** before any self-hosting (e.g. on a Pi), bind to `127.0.0.1` (for example
  `"127.0.0.1:5432:5432"`), stop publishing ports nothing on the host needs, and set
  Grafana credentials explicitly.

## Smaller things

### 5. Event creation is not atomic — FIXED

`CreateApplicationEvent` now runs in one transaction that locks the parent row with
`SELECT ... FOR UPDATE`, exactly as `DeleteApplicationEvent` does, so the round number
cannot go stale between the read and the insert. Concurrent rounds are handed out one at a
time (covered by `TestCreateApplicationEventHandler_RoundConflict`) and the `409 "round
already recorded, please retry"` path is no longer reachable in practice. The unique index
stays as a backstop. The original description is kept below.

- **Where:** `CreateApplicationEvent` in `internal/db/application_events.go`.
- **Problem:** the existence check, the `MAX(round_number) + 1` read, and the insert are
  three separate statements. The unique index catches the race, so correctness holds,
  but the loser gets a `409` and the client must retry.
- **Fix (optional):** do it in one transaction (lock the parent row as
  `DeleteApplicationEvent` does), or compute the round inside the `INSERT ... SELECT`.
  Keep the unique index either way.

### 6. PATCH cannot set `notes` to null

- **Where:** `UpdateJobApplication` (`COALESCE($3, notes)`) and
  `updateJobApplicationRequest`.
- **Problem:** a `null` or missing `notes` both mean "leave unchanged", so notes can be
  set to an empty string but never back to `NULL`.
- **Fix (optional):** usually not worth it; treat empty string as "no notes" in the UI.
  If it matters, decode into a type that distinguishes absent from null.

### 7. No rules on event order

- **Where:** `CreateApplicationEvent` / `validStatuses`.
- **Problem:** any status can follow any other (e.g. `interviewing` after `rejected`,
  events after `offer`). That is flexible for a personal tool but produces odd data and
  can create cyclic edges in `/stats/flow`, which Plotly's Sankey may not render (see
  `frontend.md` open items).
- **Fix:** decide whether to enforce a small set of allowed transitions, or leave it open
  and handle cycles in the chart layer.

### 8. Status breakdown test can flake

- **Where:** `TestGetStatusBreakdown` in `internal/db/stats_test.go`.
- **Problem:** it compares counts before and after creating rows, but `go test ./...` runs
  the `db` and `handler` packages in parallel against the same `jobtrace_test` database.
  Another package creating or deleting applications between the two reads would break the
  deltas. It passed, but it is a latent flake.
- **Fix:** run packages serially (`go test -p 1 ./...`, and the same in CI), or give each
  package its own database or schema.

### 9. Handler tests are thin

- **Where:** `internal/handler/*_test.go`, `internal/middleware/`.
- **Problem:** the request-ID and logging middleware have no tests, and the update and
  delete handlers for applications are lightly covered.
- **Fix:** add tests as the code is touched for the items above; none are urgent.

### 10. Event ordering had no tie-break — FIXED

- **Where:** the `job_application_summary` view, `GetJobApplication` and
  `GetApplicationFlow` ordered by `occurred_at` alone, while `DeleteApplicationEvent`
  ordered by `occurred_at DESC, id DESC`.
- **Problem:** `occurred_at` defaults to `now()`, the transaction timestamp, so events
  written in one transaction tie exactly. On a tie the view reported the *first* event as
  the current status while the timeline ended with the last one, and the UI offered Delete
  on an event the server refused with a 409.
- **Fix:** migration `000005_event_order_tiebreak` recreates the view with
  `ORDER BY occurred_at DESC, id DESC`, and the two Go queries now order by
  `occurred_at, id`. Covered by `TestEventOrderTiebreakOnEqualTimestamps`.

### 11. CI does not run tests serially or with the race detector — FIXED

CI now runs `go test -race -p 1 ./...`. The original description is kept below.

- **Where:** `.github/workflows/ci.yml` (`go test ./...`).
- **Problem:** item 8's flake is still live in CI — the `db` and `handler` packages run
  concurrently against the same `jobtrace_test` database. There is also no `-race`.
- **Fix:** `go test -race -p 1 ./...`.

### 12. Frontend items found in the same review

- Server validation messages are shown to the user verbatim. **Downgraded, not fixed:**
  the form checks required fields first and IDs and statuses come from routes and
  dropdowns, so the messages a user can actually reach ("job application not found", the
  409 on deleting an event) read fine.
- `x-cloak` was documented but unused, so the theme toggle briefly showed the wrong label
  before Alpine started — FIXED, the button is now cloaked.
- Write calls took no `AbortSignal` and no timeout, so a dropped network left the button on
  "Saving…" — FIXED: every request in `api.js` now gives up after 15 seconds and reports the
  server as unreachable. A write that timed out may still have reached the server.
- `http.FileServer` served browsable directory listings at `/fonts/` and `/vendor/` — FIXED,
  directory paths other than `/` are now a 404.
- Duplication worth knowing about, none of it worth fixing yet: ID parsing repeated in five
  handlers, `TestMain` duplicated verbatim in two packages (both ignoring
  `cfg.PostgresHost`), the applications table markup in both Overview and the list, and the
  status list in the DB CHECK, `validStatuses` and `format.js`.
