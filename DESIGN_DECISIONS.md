## M0

### /healthz vs /readyz

Split into two endpoints instead of one combined check.

- `/healthz` (liveness) — confirms the process is running. No dependency checks.
- `/readyz` (readiness) — confirms the app can serve traffic, by pinging Postgres
  (2s limit). The ping runs on its own goroutine: a `context.WithTimeout` alone did not bound it,
  because `lib/pq` asks Postgres to cancel and then waits for the reply, so with a frozen database
  `/readyz` never answered and `database_ready` stayed 1.

**Why:** conflating the two is a known anti-pattern — if something uses a DB-checking
endpoint for liveness, a temporary DB blip causes unnecessary restarts. No orchestrator
here yet, but implementing the split correctly now avoids retrofitting later.

**Confirmed working:** `/readyz` returned 503 while Postgres was down, flipped to 200
right after `docker compose up`; `/healthz` stayed 200 throughout.

### sslmode=disable

DB connection string uses `sslmode=disable`. App and Postgres are both on `localhost` —
traffic never leaves the machine, so there's nothing in transit to encrypt. Revisit if
app and DB are ever split across machines (e.g. Pi self-hosting).

### CI pipeline from the first commit

Set up GitHub Actions (build, vet) before any real feature work, then grew it overtime as the project continued
to add a `gofmt -l` check and, once real tests existed, a Postgres service container.

**Why:** catches regressions and formatting drift on every push instead of relying on
remembering to run checks locally.

## M1

### `application_events_unique_round` partial unique index

`UNIQUE (job_application_id, round_number) WHERE status = 'interviewing'` on
`application_events` (migration `000003`).

**Why:** round_number is computed server-side (see below), but that's a read then a
write — two requests landing close together could read the same `MAX` and both try to
insert the same round. A `CHECK` only sees one row at a time so it can't catch this,
needed an index instead. The row lock now taken before the number is read makes requests take turns,
so the index cannot be hit through the API. It stays as the database's own guard, and a violation
would be logged as a 500, since it would mean a bug. `TestCreateApplicationEventHandler_RoundConflict`
sends ten rounds at once and expects 1 to 10.

### `round_number` computed server-side

Round number for a new `interviewing` event comes from the server
(`MAX(round_number) + 1` for that application), not the request body.

**Why:** feeds conversion stats and eventually a Sankey chart, both need rounds in the
right order. Letting the client send its own round number opens the door to gaps or
duplicates from a bad client. Server-side computation kills that; the row lock covers the race the
computation alone can't, with the unique index above behind it.

### `updated_at` via trigger

`updated_at` is set by a `BEFORE UPDATE` trigger (`set_updated_at()`, migration
`000002`), not manually in each handler.

**Why:** app-managed `updated_at` is the same sync bug already avoided for `status`
elsewhere — one fact, two places, hoping every code path remembers to update both. A
trigger just makes it impossible to forget, no matter what touches the row.

### sqlc dropped, staying on raw `database/sql`

Originally planned (see `CLAUDE.md`), decided against it once the DB-backed test suite
existed.

**Why:** the strongest argument for sqlc was catching SQL mistakes (wrong table/column
names, like the real typos hit this session) at build time instead of runtime. The test
suite now catches the same class of bug against a real database — one step later than
sqlc would, but the gap that used to justify the migration effort mostly closed once
tests existed. For a project this scale, not worth the migration on top of that. Also
sidesteps fighting sqlc's static-query model once M2's search/filter needs land.

### `applied_at` defaults to the Singapore date

Migration `000004` sets `applied_at`'s default to `(now() AT TIME ZONE 'Asia/Singapore')::date`
instead of `CURRENT_DATE`.

**Why:** `CURRENT_DATE` uses the connection's timezone, which is UTC in the container, so an
application created between 00:00 and 08:00 SGT was stamped with the previous day. A calendar
date is a business rule, so the timezone is named explicitly in the schema (like the
`updated_at` trigger and the round index) instead of hidden in a server or connection
setting that differs between machines, CI and Docker. Instants stay in UTC (`timestamptz`);
only this derived date carries the timezone. A test inserts under a different
session timezone and checks the result, and fails against the old default.

**Rows written before migration `000004`** can hold the UTC date, a day behind. Migration `000007`
converts their events to the Singapore date, so such a row shows an applied date one day before its
"Applied" timeline entry. Do not recompute `applied_at` from `created_at`: since API1 the date can be
chosen, and that would overwrite chosen dates. The first event holds the right date, and only an old
row can differ from it, so this repairs exactly those (back up first):

```sql
UPDATE job_applications a SET applied_at = e.occurred_at
FROM (SELECT DISTINCT ON (job_application_id) job_application_id, occurred_at
      FROM application_events ORDER BY job_application_id, occurred_at, id) e
WHERE e.job_application_id = a.id AND a.applied_at <> e.occurred_at;
```

The Pi starts with an empty database, so it is only needed if old data is ever imported.

## M2

### `/api/stats/flow` includes a synthetic `no_update_yet` edge

Later replaced by the `waiting` stage: see [The flow follows one path per application](#the-flow-follows-one-path-per-application).

The flow query appends an `applied` → `no_update_yet` edge counting applications whose only
event is the initial `applied` one.

**Why:** flow edges come from consecutive event pairs, so an application that has not moved
past `applied` has no pair and was invisible. The Applied node then summed to fewer than the
total number of applications. Doing it in SQL keeps the counting on the server (the
frontend does no aggregation) and is exact: it counts by number of events, not by current
status, so an application that was re-marked `applied` later is not double-counted.

## Operations

### API lives under `/api`

Job-application and stats routes are mounted at `/api/...`. `/healthz`, `/readyz` and
`/metrics` stay unprefixed.

**Why:** the frontend is served from `/` by the same binary. Without a prefix the API and
the static files share one namespace: a mistyped API path falls through to the file
server and returns a plain-text 404 instead of JSON, and a browser visiting
`/job-applications` gets raw JSON. Done before any client existed, when it cost a few
route lines; later it would also break every `fetch()` call. Probes and Prometheus expect
the operational endpoints at conventional paths, so those are left alone. Prometheus
`route` labels change to include `/api`.

### Server timeouts, graceful shutdown, body limit

`main.go` builds an explicit `http.Server` (`ReadHeaderTimeout` 5s, `ReadTimeout` 10s,
`WriteTimeout` 15s, `IdleTimeout` 60s), stops on `SIGINT`/`SIGTERM` via
`srv.Shutdown` with an 8s deadline, and closes the DB pool afterwards. A middleware
(`MaxBodyBytes`, 1 MiB) caps request bodies; handlers answer an over-limit body with `413`.

**Why:** bare `http.ListenAndServe` has no timeouts, so a stalled client holds a
connection forever, and it dies mid-request on `docker compose stop`. The shutdown
deadline is below Docker's default 10s SIGKILL grace so the process exits cleanly first.
The body limit lives in middleware so it covers every route, including future ones. 1 MiB
is far above any real payload (a few KB of notes) while still bounding memory use.

### Frontend served from disk by the API binary

`GET /` is served by `handler.StaticHandler` over `web/static/` (read from disk, relative to
the working directory like `migrations/`; the Dockerfile copies `web/` to `/web`). It sets
`Cache-Control: no-cache`. Unmatched `/api/` paths never reach it: `handler.APINotFound`, which
sits in front of the router, answers them with a JSON 404.

**Why:** reading from disk keeps the edit-and-refresh loop instant, where `embed.FS` would
need a rebuild per CSS change. There is no build step to fingerprint filenames, so `no-cache`
(revalidate every load, 304 when unchanged) stops stale files without hashing. The JSON 404
is the practical payoff of the `/api` prefix: a mistyped API path no longer falls through to
the file server. A wrong method on a known API path still returns `405`.

## M3

### Logs are JSON on stdout; only `level` is a Loki label

The app logs through `slog`'s JSON handler (set first in `main()`, so the `log` package's
output is JSON too) and Alloy parses it in a `loki.process` stage limited to the app's
container. `level` becomes a Loki label; `request_id` stays in the JSON body and is queried
as `{container="jobtrace-app"} | json | request_id="<id>"`. Postgres, Grafana and the other
containers log plain text and pass through unparsed.

**Why:** an early plan originally called `request_id` the correlation *label*. A label value
that is unique per request creates a new Loki stream per request, the standard
high-cardinality mistake that bloats the index and slows queries. `level` has a handful of
values, so it is safe and useful to filter on. Querying `request_id` from the body costs a
JSON parse at query time, which is negligible at this volume, and it does not depend on
Loki's structured-metadata support. Fatal startup errors are `slog.Error` plus `os.Exit(1)`
rather than `log.Fatalf`, so they are logged at ERROR, not INFO.

`route` became a second label later: see
[Observability after the first deployment](#observability-after-the-first-deployment).

### Latency buckets start at 1ms; the dashboard has RED, pool saturation and recent errors

**The dashboard described here was later rebuilt**: see
[Observability after the first deployment](#observability-after-the-first-deployment).

`http_request_duration_seconds` uses buckets `0.001 … 2.5` (11 buckets, with an edge at 0.1
for the "slow" threshold) instead of `prometheus.DefBuckets`. DB pool state is exposed with
the client library's `NewDBStatsCollector` (`go_sql_*`), and the dashboard gained p50/p95/p99,
connections in use against the cap, pool waits per second and average wait, and a Loki panel
of `level="ERROR"` lines (slog writes levels uppercase) and 5xx completions. Business metrics, host metrics (node exporter),
heatmaps and alerting are deliberately left out. (Alerts were added later, see
[Alerts](#alerts).)

**Why:** a quantile is interpolated inside one bucket, so its error is at most that bucket's
width. Measured before the change, 239 of 240 requests fell in the first (≤5ms) bucket, so
every percentile was a guess inside 0–5ms. Pool waits matter more than the in-use gauge
because Prometheus scrapes every 30s and a connection is held for milliseconds, so a sampled
gauge reads ~0 even when the pool of 3 saturates; the wait counters record every wait between
scrapes. The old series stop updating on deploy, so graphs show coarse latency before the
change and finer after.

### Every db function takes a `context.Context`; a cancelled request cancels its query

The `internal/db` functions take `ctx` first and use `BeginTx`, `QueryContext`,
`QueryRowContext` and `ExecContext`. Handlers pass `r.Context()`.

**Why:** tracing needs it, because a span travels in the context and a database span can only be
a child of the request's span if the db function receives that context. It also changes behavior
on its own: when the client disconnects, `r.Context()` is cancelled and the query stops. Checked
by holding a table lock so a request blocked, then hanging up after 2s: the blocked query was
gone from `pg_stat_activity` about 2s later, while the lock was still held. An unused `ctx`
parameter is not a compile error, so a missed conversion goes unnoticed: grep for
`\.(Query|QueryRow|Exec|Begin)\(` in `internal/db` after any change.

**Side effect:** the cancelled query comes back as `pq: canceling statement due to user request
(57014)`, not `context.Canceled`. `serverError` therefore checks `r.Context().Err()` instead of
matching the error text, logs a cancelled request at info and answers 499 (OBS3).

### Traces: OTel SDK to Tempo 3.0 in monolithic mode, no Kafka

Spans go from the app over OTLP/HTTP to Tempo 3.0.4 (pinned), run as a single process
(`target: all`) on local disk. Grafana reads it as a third datasource. Only the query API (3200)
is published, bound to `127.0.0.1`; spans arrive on 4318 over the Compose network. The app has no
`depends_on` for Tempo.

**Why:** Tempo 3.0's distributed mode needs a Kafka-compatible queue, which is out of scope.
Monolithic mode does not, which I checked by running it. `compaction:` is not a valid top-level
key in 3.0 (Tempo rejected it); retention is `overrides.defaults.compaction.block_retention`.
`Init` never connects, and with no collector the app answered 200 on every request and shut
down in 0.17s, so a Tempo outage cannot take the API down. The HTTP exporter is not lighter than
gRPC in dependencies: it still pulls the gRPC modules.

**Which requests, and in what order:** `otelhttp` starts a span only for paths under `/api/`;
static files, `/metrics` and the probes would only bury the API traces. `Tracing` sits just
inside `RequestID` (`SecurityHeaders`, `RequestID`, `Tracing`, `Logging`, `Recover`, `MaxBodyBytes`, mux). `RequestID` passes on
a copy of the request and the mux records the matched route on the request it is given, so with
`Tracing` outside it every span was named just `GET`. Now they read `GET /api/job-applications/{id}`.

**Database spans:** `otelsql.Open` replaces `sql.Open` (v0.44.0, community-maintained and
pre-1.0, so pinned). Each query is a child span only because Stage 1 passes the context in.
It records the SQL text with `$1` placeholders, not values. `sql.conn.reset_session` spans are
turned off: the readiness ping belongs to no request, so each check was stored as a trace of its own,
about 2,700 a day. `sql.rows` spans are kept.

### Telemetry is kept for 7 days; Docker's own log files are capped by size

Loki and Tempo both keep 7 days (168h). Loki runs from `observability/loki-config.yaml`, its stock
single-node config plus `retention_period: 168h` and the compactor's retention switched on, and is
pinned to 3.7.7 because the config was checked against that version. Every service's Docker log is
capped at 2 files of 5 MB through one shared `x-logging` block. Prometheus keeps its 15-day default
and its 30s scrape interval, which I estimate at 10-25 MB over 15 days.

**Why:** without a `retention_period` Loki keeps every line forever, and Docker's `json-file` log
has no limit and is deleted only with the container. Seven days covers a problem that happens on a
Friday and is looked at on Monday, and costs a few MB. Loki can only cap by age, so the size cap is
Docker's job. The Docker file is only a buffer for `docker logs` and Alloy: Loki holds the
searchable copy.

**Checked:** on a throwaway Loki with 24h retention and 1-minute compactor timers, a log line
timestamped 30 hours old was deleted and a fresh one kept. Two things to expect in real use.
Deletion is per chunk, not per line: a chunk with a recent line in it is kept whole, and real
chunks close after 30 minutes idle or 2 hours. And it is slow: the index reached the compactor only
after Loki's ~15-minute rotation, so with the default timers logs go roughly 7 days plus a few
hours after they were written. A deleted line can still show in queries until the ingester drops
its in-memory copy. Not checked: Tempo's retention, only that the setting is in its running config.

**Load tester:** measured with 3,000 requests at ~1,750/s, 99% of spans reached Tempo, nothing was
dropped, and a request costs about 209 bytes of log (plus ~60 of Docker wrapper) and about 1.3 KB
of trace on disk. Traces are the big cost: ~78 MB per 10 minutes at 100 requests/s, against ~14 MB
of logs. The SDK reads the sampler from the environment, so a load run can set
`OTEL_TRACES_SAMPLER=parentbased_traceidratio` and `OTEL_TRACES_SAMPLER_ARG=0.1` to keep 10%,
with no code change. The 5 MB x 2 Docker cap rolls over within minutes under load; Alloy kept up
and Loki has the full history.

### Log lines get trace_id and span_id from a slog handler

`telemetry.NewTraceHandler` wraps the JSON handler in `main.go` and adds `trace_id` and `span_id` to
any record whose context carries a span. The request log and the handlers' error log use `InfoContext` and
`ErrorContext` so the handler sees the context. `Tracing` also puts the request ID on the span, so
a trace can be found from the ID the UI shows on a 500. The IDs stay in the JSON body, not Loki
labels, for the same cardinality reason as `request_id`; no Alloy change was needed.

**Why a handler and not a helper at each log site:** the field names live in one place, and a new
log site picks the IDs up by passing a context. The limit is the same as a helper's: a plain
`slog.Info` has no context, so it gets nothing. Today that is only startup and shutdown lines and
the readiness probe's error, none of them traced requests. A linter such as `sloglint` could
enforce context-taking calls in CI; not added.

**Pitfalls handled, each with a test that fails without the fix:** `WithAttrs` and `WithGroup` return
the wrapped handler (returning the inner one silently drops the IDs after `logger.With(...)`), and
`Handle` clones the record before adding to it, since copies of a `slog.Record` share state. Under
`WithGroup` the IDs nest inside the group; nothing here uses groups. The request ID is only put on
the span when there is one. An unsampled trace still logs a `trace_id`, which will matter when a
load test samples traces: those links lead nowhere.

**Checked against real data:** a forced 500 logged its `ERROR` and `INFO` lines under one trace ID;
Loki returned them, and Tempo found the same trace by searching the request ID. The failed trace is
marked as an error and spans keep their route names.

### Grafana datasource uids are `prometheus`, `loki` and `tempo`

The three provisioned datasources had uids like `P8E80F9AEF21F6940`, which the dashboard JSON
repeated 13 times and which the Loki-to-Tempo trace link has to name. They are now `prometheus`,
`loki` and `tempo`, in `datasources.yml` and in every dashboard reference.

**How it was done:** Grafana already held the datasources under their old uids and a provisioned
datasource cannot change uid in place, so one start ran with a `deleteDatasources` block, which
deleted all three and recreated them with the new uids. That block was then removed, and a second
start was clean. Anything that pointed at an old uid, such as a saved Explore link, no longer
works. Checked in Grafana's provisioning log only; the panels were not rendered by me.

### Logs and traces link both ways in Grafana

The Loki datasource has a derived field that matches `"trace_id":"(\w+)"` in each log line and
links it to the `tempo` datasource ("Open trace"). The Tempo datasource has `tracesToLogsV2`
pointing at `loki`, with a custom query `{container="jobtrace-app"} | json | trace_id="<id>"` and a
one-minute window either side of the span ("Related logs"). Both are provisioned in
`datasources.yml`. The Loki query is the same one used by hand, which is why `trace_id` stays in
the log body and is not a Loki label.

**Checked:** the YAML parsed, a throwaway Grafana stored the settings with `$$` resolved to `$`, the
regex matched all 21 real log lines that carry a trace ID and none of the 50 that do not, and both
links worked by hand: a log line opened its trace, and the span's "Related logs" opened that request's
log line.

**Two things that cost time, worth remembering.** Derived-field links are added in the browser, not by
Loki's response, so they cannot be checked through the API, and a Grafana tab opened before a
datasource change keeps the old settings: after changing a provisioned datasource, hard-refresh
(Ctrl+Shift+R) before concluding it did not work. And Tempo's search with no start and end only sees
very recent traces: the same query returned 0 of 19 stored traces until a request was made seconds
earlier, and all 19 with an explicit window. Give a start and end when searching by hand.

### Hardening after the 2026-12-17 review

- **Go 1.26.12 and `x/net` 0.65.0.** `govulncheck` reported 19 reachable standard-library
  vulnerabilities on 1.26.6, one of them a crash involving `MaxBytesReader`; it reports none now.
  `go.mod` states the floor (`go 1.26.12`) and the Dockerfile builds on `golang:1.26.12`.
- **JSON bodies only (415).** `decodeJSON` refuses any `Content-Type` other than
  `application/json`. A page on another site can send a `text/plain` POST to this server without
  the browser asking first (a "simple request"), but it cannot send `application/json` without a
  preflight, which the server never approves. The frontend already sends the header. This does not
  stop DNS rebinding; that is not covered.
- **Trace headers are not trusted.** `otelhttp.WithPublicEndpointFn` makes every request start its
  own trace, with the sender's `traceparent` kept only as a link. Otherwise a forged header could
  attach spans to any trace ID.
- **Security headers:** `nosniff`, `frame-ancestors 'none'` and `Referrer-Policy: no-referrer`. No
  full Content-Security-Policy, because Plotly comes from a CDN and Alpine evaluates expressions.
- **Panics:** `Recover` sits inside `Logging`, so a panic becomes a logged ERROR (with stack and
  request ID) and a counted 500. Before, net/http dropped the connection and nothing was counted.
  If the handler had already started its response, no 500 can replace it (writing one appended an
  error object to a half-sent body under a 200 and counted it as a 200), so `Recover` logs and counts
  the panic and re-raises `http.ErrAbortHandler`, which cuts the connection: the client sees a failed
  response, usually none at all for a small body. Found in the second review.
- **Cancelled requests** are logged at info, not error, and answered with 499, nginx's code for
  "client closed request". Nobody receives it; it is for `http_requests_total` and the logs, so that
  closing a tab mid-load does not show in the dashboard's error rate (which counts 5xx) or mark the
  trace's request span as failed. `serverError` picks between this and a logged 500, so the handlers
  cannot log one thing and answer another. **Trade-off:** 499 is not a registered status code.
- **Connection string:** `Config.DSN()` builds a `postgres://` URL with `net/url`. The old
  `key=value` string broke on a password with a space or quote (checked against a real Postgres).
- **Non-root container:** `USER 10001:10001`. The app only reads `/migrations` and `/web` and
  writes nothing, so it also runs under any other user ID. `COPY --chmod=0755` fixes the permissions
  in the image: from a checkout made with a strict umask the files were root-only, and the non-root
  user could not read `/web` (checked with a build context whose files were readable by the owner only).

### Pinned images, restart policy, memory limits, log filter and dashboard

- **Images pinned by version and digest** (`tag@sha256:...`), in both the Compose file and the
  Dockerfile. A tag can be repointed at a new build, so `latest` (or `postgres:16`) can change
  under an unchanged file; a digest cannot. The tag stays for readability, and Docker pulls by
  digest. All eight images were checked to have amd64 and arm64 builds. Chosen versions:
  Prometheus v3.17.0, Grafana 13.2.8 (same minor as the Pi's 13.2.1, which the dashboard was
  saved with), Alloy v1.23.0, Postgres 16.16; Loki 3.7.7 and Tempo 3.0.4 stay at the versions
  their configs were checked against. The price is that nothing updates itself: a bump is a
  deliberate change to the tag and the digest.
- **`restart: unless-stopped` on every service.** Without it, a reboot, a Docker restart or a
  crash leaves the stack down until someone runs `docker compose up`. `unless-stopped` restarts
  on any exit except one you asked for. Checked: after a Docker engine restart the containers came
  back, and a container whose process exited on its own was restarted. `docker kill` counts as a
  manual stop, so a container killed that way stays down; that is Docker's behaviour, not a gap.
- **Memory limits** (`mem_limit`): app 64 MiB with `GOMEMLIMIT=48MiB`, Postgres 256, Loki 256 with
  `GOMEMLIMIT=200MiB` (raised from 192 on 2026-12-24, after it held 156 on the Pi with under a day of
  logs), Tempo 384, Alloy 384. They keep a leak in one container from starving the Pi's other services;
  the restart policy brings a killed container back. Prometheus and Grafana have none because the
  Pi's existing ones are reused. The limits are first guesses, to be adjusted after a week on the Pi.
  Without `memswap_limit`, a container may also use swap up to the same amount again if the host
  has any; check `swapon --show` on the Pi. Tempo and Alloy have no `GOMEMLIMIT`; they are Go
  programs too and Go does not read the container's limit, so they could be killed at their cap
  instead of collecting garbage harder. Values (about 75-80% of each cap) wait for real Pi data.
- **Alloy and Tempo were raised after the first deployment** (Alloy from 128 MiB, Tempo from 256).
  On the Pi, Alloy never finished starting at 128: after about 40 minutes it had read 589 GB from
  disk, held 116 MiB, used half a core and logged nothing. It was not killed, so it showed as
  running and `deploy.sh` reported success. At 384 it started and used 199 MiB. The rehearsal ran on
  an x86 PC and did not show this. Tempo was working but used 220 of its 256 MiB. The worst case for
  the JobTrace containers rose from 896 MiB to 1280. A limit reserves nothing.
- **Alloy collects only `jobtrace-*` containers** (a `keep` rule on the container name, which the
  Compose file sets explicitly). Alloy sees every container on the Docker host, so on the Pi it
  would also have shipped recall-dsa's and the monitoring stack's logs. Checked with a decoy
  container: absent with the rule, present without it.
- **Dashboard** (later rebuilt, see
  [Observability after the first deployment](#observability-after-the-first-deployment)): the rate,
  error-rate, p95 and overall-rate panels exclude `GET /metrics`, so
  Prometheus's own scrape is not counted as traffic (the latency percentile panel already did).
  The "Rate (per-route)" panel had a saved "show only this series" override, left over from a
  click on the legend, that hid every route but `/metrics`; it is removed. The error-rate panel
  shows "no traffic" when the app is idle: with the scrapes no longer counted the query divides by
  nothing and returns no data, where before the scrapes kept it at 0%.

### Passwords: typed into `.env`, no defaults

`.env.example` shipped `POSTGRES_PASSWORD=changeme` and the README said to copy it, so following the
README gave a database with a known password; Grafana had no password set and was `admin` / `admin`.
Now both passwords are empty in `.env.example` and the user types their own. Compose reads them as
`${VAR:?message}`, so `docker compose` stops with a message naming the variable when one is empty
(it checks the whole file, so even `docker compose up -d postgres` needs both). The app and the tests
also refuse an empty `POSTGRES_PASSWORD` (`config.Load`).

**Quoting.** Compose reads a `$` or `#` in an unquoted `.env` value as a variable or a comment, so
a password with one must be in single quotes, which Compose and godotenv (the app and the tests)
both take literally. The one character that cannot be used is a single quote. Checked with
`p@ss $w:rd #1 "x" &=%`: the containers received it exactly, the app connected, Grafana accepted
it and rejected `admin` / `admin`, and the Go tests passed with it.

**First start only.** Postgres sets its password when it creates the data volume and Grafana stores
its admin password in its database, so changing `.env` later does nothing alone. The README gives the
`ALTER USER` and `grafana cli admin reset-admin-password` commands; both were checked.

**A trap while testing.** The Postgres image trusts connections from 127.0.0.1 without a password,
so a test run from inside Postgres's own network namespace passes with any password. Password checks
have to come from another container or the host's published port.

**Settled later** by the Compose split (see that entry): the Pi does not load the file that asks for
`GRAFANA_ADMIN_PASSWORD`. Secrets in
`.env` can be read by anyone who can run `docker inspect` on the host; Kubernetes Secrets are the
better home once we get there.

### Ports are published on one address each

Docker publishes `"3000:3000"` on every network interface, and its own firewall rules sit ahead of
`ufw`, so a firewall rule would not have protected the database or Loki on the Pi. The address in
the port mapping is the control. The app is `${APP_BIND_ADDRESS:-127.0.0.1}:8081:8080`: the Pi's
`.env` sets the Tailscale address, so the app is reachable over Tailscale and nowhere else, as
recall-dsa already is. The default is localhost, not a required value: forgetting it leaves the app
unreachable, not exposed. 8081 because the Pi's 8080 belongs to recall-dsa. Postgres, Loki, Tempo,
Prometheus, Grafana and Alloy's debug UI are `127.0.0.1` only (the Pi's Grafana runs on the host
network, so it still reaches Loki and Tempo on localhost); Tempo's 4318 and Alloy's other ports are
not published at all. Containers reach each other by name on the Compose network, so none of this
affects them.

**Checked** on the PC, which has a LAN address and a Tailscale address: with the default, every port
answered on `127.0.0.1` and was refused on both others; with `APP_BIND_ADDRESS` set to the Tailscale
address, 8081 answered there and nowhere else. Metrics, logs, traces, the Grafana datasources, the
Alloy UI and the database tests all still worked.

**Alloy's debug UI** shows the log pipeline as a graph and whether each stage is healthy. It is not
needed day to day (`docker logs jobtrace-alloy` usually says why logs are missing), but it is
the quickest way to see a broken pipeline, so it is kept on localhost, and reached on the Pi through
an SSH tunnel.

**On the Pi, Prometheus** runs on the host network and must scrape `<tailscale-address>:8081`, because
the app no longer listens on localhost. That address goes in the Pi's own `prometheus.yml`, not in
this repo. `/metrics` is on the app's port, so anything on the tailnet can read it (counts and
timings only).

**Not yet checked:** the Pi itself (the Tailscale bind across a reboot, the LAN refusal) and whether
its Docker version exposes `127.0.0.1` ports to the LAN. Both are on the list in
`PLAN.md`.

### CI: pinned versions, static analysis, vulnerability scan and image build

**What:** `.github/workflows/ci.yml` now pins its inputs and has three new checks.
- **Pinned:** the actions are pinned to a commit (checkout v7.0.1, setup-go v7.1.0), with the tag in a
  comment, because a tag can be moved to different code. The Go version comes from the `go` line in
  `go.mod` (`go-version-file`), so a Go upgrade is one edit. The CI Postgres is the same
  `postgres:16.16@sha256:...` as Compose. The two tools are pinned by version (`staticcheck` v0.8.2,
  `govulncheck` v1.11.0).
- **`staticcheck`** fails the build. It finds likely bugs and suspicious code that `go vet` does not.
- **`govulncheck`** reports known vulnerabilities the code can reach (DEP1 was 19 of them, and nothing
  in CI noticed). A finding is a warning, not a failure: a new one can appear before a fixed Go
  version exists, and that should not turn every build red. Exit code 3 means "found something" and
  becomes a warning annotation; any other failure (the tool could not run) still fails the step.
- **Image job:** a second job builds the image and tries it, then publishes it (see "Publishing the
  image").

**Why not `golangci-lint`:** it runs dozens of linters and needs a config file, which means more to
maintain and style complaints to argue with. `staticcheck` is one tool with almost no settings
(KISS); it can be swapped later.

**Gotcha:** `govulncheck` is installed and run as a binary, not with `go run`, because `go run`
turns every non-zero exit code into 1 and the warning branch would never match.

**Found when adding them:** two `staticcheck` warnings, both fixed: an error message starting with a
capital letter, and `TestUpdateJobApplication` ignoring the error from the update (it would have
failed with a confusing message instead of the real error). `govulncheck` found nothing.

**First run on GitHub (2026-12-21):** both jobs passed, and the `govulncheck` step reported no
vulnerabilities. The exit-code 3 (warning) case has only been run locally, on Go 1.26.6.
Action pins are updated by hand (there is no Dependabot).

### Test setup: configurable host, clean start, still one shared database

**Host:** both `TestMain` functions forced `localhost`, so the tests could not reach a database in
another container or on another machine (the Kubernetes work needs that). `TEST_POSTGRES_HOST`
overrides it; unset, it is still `localhost`, so local runs are unchanged.

**Clean start:** each package deletes every application (events go with them, `ON DELETE CASCADE`)
before its tests run. Rows from an earlier run that crashed before its cleanup can no longer pile up,
and new tests can assume empty tables, which an exact-value test of the funnel rates needs.

**What was not changed:** the two packages still share `jobtrace_test`, so `-p 1` stays. The existing
tests already cope with shared data (before/after deltas, unique company names), so the clean start is
not what makes them pass. A database per package would remove `-p 1`, but it changes `TestMain`, CI
and the README to save about a second, so it was left out (KISS).

### Repeated code (QA4)

- **`internal/testdb`** holds how a test reaches its database (the `.env` file, the
  `TEST_POSTGRES_HOST` override, the database name), which three test packages each spelled out. It
  is an ordinary package because Go cannot import another package's `_test.go` files, and nothing
  but tests imports it, so it is not in the server binary. It does not run migrations: it would have
  to import `internal/db`, whose own tests import it, and Go refuses that import cycle.
- **`pathID`** reads a numeric ID from the URL or answers 400, in place of six copies.
- **Left alone:** the `applied_after` and `applied_before` filters parse dates much as
  `parseDateField` does, but that one refuses dates before 2000 and words its errors differently, so
  merging them would change the API.

### Test coverage: what was added, and what was left out

Statement coverage was 56% (`go test -coverpkg=./internal/...,./cmd/... -coverprofile`); it is about
81% now. Go measures statements only, not branches, so the uncovered lines were also read by hand.

**Added:**
- Handlers: get, update and delete one application, the funnel and flow endpoints, every list query
  parameter (each one has to reach its filter, and bad values get a 400), and one table that gives every
  handler a failing database and expects a JSON 500 that does not leak the cause. A second table checks
  that an id that is not a number gets a 400 before any query runs.
- Database: every list filter (case-insensitive substring, status, date bounds including the day itself,
  AND between filters, an empty result is `[]` and not null) and exact funnel numbers, including the
  zero-division guards and an application with two interview rounds counting once.
- Migrations: all migrations up, every down migration one by one, nothing left behind (no table, view or
  function), then all up again, in a database of its own (`jobtrace_migrate_test`) so the shared test
  database is not touched.
- Probes: `/healthz` answers without the database, `/readyz` is 200 with it and 503 without it.

**Each new test was checked by breaking the code it covers** (for example `ILIKE` to `LIKE`, `<=` to
`<`, a forgotten `DROP FUNCTION`) and confirming the test fails.

**Left out on purpose:**
- Frontend tests: the realistic tools (Jest, Playwright) need Node, which the project forbids. The
  alternative is a manual checklist.
- `main()` and `telemetry.Init`: wiring, which the Kubernetes work will exercise anyway.
- The error branches of `RunMigrations` and the transaction errors inside the create functions.

**Noticed on the way:** the three database setups (db, handler, and the probe test) repeated about
fifteen lines; see "Repeated code" above (QA4).

### Small API fixes: search text, offer rate, unknown paths, input limits

**Search text is data, not a pattern (API4).** The company and role filters wrapped the typed text in
`%...%` and used `ILIKE`, so `%` and `_` acted as wildcards and `\` as an escape: `100%` also found
`1000`, a lone `%` found everything, and `back\slash` found `backslash`. The text is now escaped
(`containsPattern`) and the query says `ESCAPE '\'`. It was never an injection (the value was always
a parameter), only a search that matched too much.

**Offer rate of interviews (API7).** It divided "applications with an offer" by "applications with an
interview", so offers that skipped the interview (a direct hire) pushed it past 100%. The numerator is
now applications that have both an interview and an offer. `offered` (the count shown on the Overview
page) and `offer_rate_of_total` still count every offer. So with 3 offers and 2 interviewed applications,
one of them offered, the page shows 3 offers and a 50% offer rate of interviews.

**Unknown API paths (API5).** The frontend is registered as `GET /`, which matches every path, so
the router answered `POST /api/typo` with a plain-text 405: it believed the path existed and only the
method was wrong. `handler.APINotFound` wraps the router: for an `/api/` path it asks whether any real
API route exists for that path under any method. If not, it answers a JSON 404; if so, the router's 405
(with its Allow header) stands. Paths outside `/api/` stay 405, which is right for static files. Simpler
option rejected: a catch-all `/api/` route for every method, which would also turn a wrong method on a real
route into a 404. The wrapper hands the router the caller's own request, because the router records the
matched route on it and logging, metrics and tracing read it afterwards. Unmatched requests have an empty
`route` label in the metrics, as the 405s did before.

**Input limits (API2).** Postgres cannot store a NUL character or bytes that are not UTF-8, so those came
back as a 500; the largest page number overflowed `page * page_size` into a negative OFFSET (another
500); and text had no length limit beyond the 1 MiB body. Now: `company` and `role_title` 200
characters, `notes` 10,000 (applications and events), `page` 1 to 1,000,000, all a 400 whose message
names the field. Limits count characters, not bytes. The search parameters get the same checks. A
`page_size` above 100 is still capped silently, as before. Chosen as generous for a single user, to
refuse mistakes and abuse rather than shape the data; a limit is one constant in
`internal/handler/input_checks.go`.

**Found while checking:** only the very largest page number overflowed; others such as 92233720368547758
returned an empty page. The cap covers both.

**Not changed then:** the form fields have no `maxlength` (later decided against, see "Frontend
fixes"), and leading and trailing spaces were still stored as typed (names are trimmed since API3).

## Frontend fixes (UI1 to UI5)

### The Stats chart reports a failed draw

`stats.js` wraps the Plotly draw in `try/catch`. On an error it logs to the console, purges the
half-drawn chart and shows "Couldn’t draw the chart, so the flow is shown as a table only." with
a Retry; the flow table below carries the same data.

**Why:** only a failed script download used to be handled, so if Plotly loaded but threw (for
example on odd data such as the cycles in API10) the page said "Loading the chart…" for ever.
The message no longer blames the library because the two failures look the same to the user.

### Phone layout: stacked rows, not a scrolling table

Under 640px the two applications tables (Overview's recent list and the Applications list) turn
each row into a stack: company and status, then the role, then "Applied" and "Last update" with
their labels. Other tables, such as the Stats flow table, still scroll sideways. The markup sets
explicit ARIA table roles and the header row is hidden visually, not removed.

**Why:** at 390px only the Company column was visible, so status and dates, the things the page
exists to show, sat off screen. `design.md` had said "plain scrolling table, cards only if testing
shows it does not fit" and `frontend.md` said "stacked cards"; testing showed it does not fit, so
`frontend.md` won and `design.md` was updated. **Trade-off:** changing `display` on table elements
can drop table semantics for screen readers, hence the explicit roles. The accessibility tree in
Chrome still reports one table, five rows and 20 cells; VoiceOver and TalkBack were not tried.

### Long text wraps

`overflow-wrap: anywhere` on headings, table cells, notes and banners. One 170-character company
name or a long URL used to make the whole page 2,173px wide at phone size; now nothing overflows.

### Focus after a delete confirmation

Asking moves focus to Cancel (the safe choice), cancelling returns it to Delete, and a deleted
event leaves focus on the Timeline heading. **Why:** the buttons are swapped in place, which
removes the focused element and drops focus to the top of the page for keyboard and screen-reader
users.

### Supported browsers

The last two years of iOS Safari and Chrome (Chrome 116+, Safari 17.4+); no fallback for
`AbortSignal.any()`. **Why:** both versions are more than two years old, so a fallback would be
code for browsers outside the target. If an older device ever matters, the fix is a few lines in
`api.js` that combine the two signals by hand.

**Not changed:** the form fields still have no `maxlength` (a typed value over the limit comes back
as the API's 400 message). Adding it would stop typing silently at the limit, and the browser counts
UTF-16 units while the API counts characters.

## Shared code and stored data (API3, API6, API8)

### Related reads share one snapshot (API6)

`ListJobApplications` (the count and the page) and `GetJobApplication` (the header and the
timeline) now run in one read-only `REPEATABLE READ` transaction, started by `beginSnapshot`.

**Why:** Postgres gives every statement its own snapshot by default (`READ COMMITTED`), so a write
between two reads could show a total that disagrees with the rows, or a header that disagrees with
the timeline. A read-only transaction at this level cannot fail with a serialization error, so there
is no retry logic. **Cost:** two extra round trips (`BEGIN`, `COMMIT`) and a trace span per call.
**Checked:** stress tests run writers flat out while a reader checks that the answer is consistent;
on the old code both fail within the first few reads (3 of 3 and 3 of 3 runs), on the new code both
pass over 1,500 reads each. **Not covered:** the Stats page makes three separate HTTP requests,
which no database transaction can span; fixing that would need a combined endpoint.

### Request bodies are strict, and names are trimmed (API3)

`decodeJSON` refuses a key the request does not take (`DisallowUnknownFields`, turned into a 400
that names the key) and refuses anything after the JSON value. The create and update handlers trim
`company` and `role_title` with `trimField` before any check, so the empty check and the 200-character
limit judge what will be stored. `notes` is left exactly as typed.

**Why:** `PATCH {"compnay": "Acme"}` used to answer 200 and change nothing, so a typo looked like
success. `{"a":1}{"b":2}` was read as the first object and the second silently dropped. `"Acme "` was
stored with its space, so it displayed differently and had to be typed with the space to be found.
**Trade-offs:** less tolerance for a client that sends extra keys, which does not matter for a
single-user tool with one client that sends only known keys. Notes are prose, where leading
spaces and a trailing newline can be deliberate, so they are not trimmed. Trimming applies to new
writes only; rows already stored are not rewritten, and the search parameters are not trimmed.
**Limits:** `encoding/json` matches key names case-insensitively, so `Company` still works. The
decoder's unknown-key error is plain text with no type, so the key is read from the message
(`json: unknown field "x"`), covered by a test. **Found while testing:** the check for trailing data
first decoded into an empty struct, which `DisallowUnknownFields` also applies to, so a second
object was reported as `unknown field "name"`; it decodes into a `json.RawMessage` now.

### The database refuses rows the API would never write (API8)

Migration `000006` adds `job_applications_company_not_blank` and `job_applications_role_title_not_blank`
(`CHECK (company ~ '\S')`, so empty and whitespace-only are refused) and replaces the unnamed event
check with `application_events_round_matches_status`: an `interviewing` event needs a round above 0,
every other status needs none.

**Why:** the API enforces these, but only the API did. A hand-written INSERT, a restore or a later
job could store them, and one `interviewing` event with no round makes `'interviewing_round_' || NULL`
NULL in the flow query, which fails to scan, so `/api/stats/flow` errors for every application
(reproduced with a temporary test). Now, before the Pi has real data, is the cheapest moment.
**Found while testing:** a `CHECK` only fails when its result is *false*, and `NULL > 0` is *NULL*, so
`(status = 'interviewing' AND round_number > 0) OR (...)` let a NULL round through. The new test
caught it, and the constraint now says `round_number IS NOT NULL AND round_number > 0`. **Not
added:** database length limits, which would duplicate the API's 200 and 10,000 in a second place.

**Operations:** the migration fails and changes nothing if an existing row breaks the new rules. The
file's comment holds two queries to look first. golang-migrate marks the database dirty after a
failed migration and refuses to start until it is forced, so check before deploying. Checked on the demo
seed (26 applications, 57 events): no violations, up and down both apply, and down restores the
original constraint exactly. No dev database existed on the machine this was done on, so it was
not checked against one.

## Dates and status order (API1, API9, API10)

### Application and event dates are calendar dates you can choose (API1)

`application_events.occurred_at` is now a `DATE` (migration `000007`; it was a `TIMESTAMPTZ` defaulting
to `now()`), and `applied_at` is a date as before. The frontend shows dates only, no times.

**Why dates, not timestamps:** the dates are cross-checked against emails, and a day is the most that
matters when logging an interview. A time of day was never something the user could choose and only
added a second thing to explain.

**Migration:** `000007` is lossy (time of day is dropped; rows convert using their Singapore date) and
its down migration puts events back at midnight Singapore time. It cannot fail on existing data. On the
demo seed all 26 applications kept their current status through up and down. `docker/seed-dev.sql` now
writes dates and orders its inserts oldest first, so ids follow time.

**Choosing dates:** `POST /api/job-applications` and `PATCH /api/job-applications/{id}` take an
optional `applied_at`, and `POST .../events` takes an optional `occurred_at`, as `YYYY-MM-DD`. Left out,
the date is today in Singapore (asked of Postgres, so Go needs no tz database).

**Rules:** a date cannot be in the future (400); it cannot be before the application's newest update
(409 `occurred_at cannot be before the previous update, which is dated ...`), so interview 2 cannot come
before interview 1; the same day is allowed, and the event id breaks the tie (ids only grow, so "newest"
is still the highest `(occurred_at, id)`). Changing `applied_at` moves the first event with it, because
the two must agree, and cannot go past the date of the second event (409). Dates before 2000-01-01 are
refused as typos. The view, `DeleteApplicationEvent`, the detail timeline and the flow query all order by
`(occurred_at, id)`.

**Checked:** mutation checks (future dates allowed, backwards dates allowed, applied date not moving
the first event, applied date allowed past the second event, first event ignoring the chosen date, 409
turned into 400) each fail the intended tests. The row lock that stops an event being added between
the update's date check and its write has its own test, which fails without the lock (added after the
third review). **Not covered:** a real dev database.

**In the page:** an "Applied on" input on the add and edit forms and a "Date" input on the add-update
form. The whole flow was driven in headless Chrome against a built image and a throwaway Postgres. **Not
covered:** a browser in another time zone (the page's "today" is computed for Singapore).

**Past midnight:** the forms computed "today" once, so a tab left open overnight offered yesterday as
the default and latest date, and an update could be logged a day early (found in the third review).
They now recompute it when the user comes back to the page, and leave a date the user picked alone. A
timer would also cover a tab that stays in front over midnight, which is rare enough to skip.

### Status order is not restricted (API10)

**Replaced after the first deployment**: see [Status order is enforced](#status-order-is-enforced).

Any status can follow any other. A rejection can be reversed, or an offer withdrawn then revived,
and rules would turn each of those into a 409 the user has to work around. The worry was that loops
would break the Sankey; they do not. Plotly 2.35.0 drew a flow with `applied <-> offer` and
`rejected <-> interviewing_round_1` edges (4 nodes, 6 links), with the loops as looping ribbons.
Interview rounds still only go up in the order they were logged, and dates cannot go backwards (above).

### `PATCH` still cannot set `notes` to null (API9)

Accepted. A missing key and `null` both mean "leave unchanged", so notes can be cleared only by
sending `""`, which is what the edit form does, and the detail page hides empty notes. Telling the
two apart would need a three-state field (absent, null, value) in every update request, for no
visible difference.

## Preparing for deployment

### An older release starts on a newer database (REL6)

Migrations run at startup, and golang-migrate stops with `no migration found for version N` when the
database's version has no file in the release. So after any release with a migration, going back to the
previous image failed to start, exactly when it was needed.

`RunMigrations` now compares the database's version with its newest file. If the database is newer and
its last migration finished, it logs a warning and starts without migrating. A database left dirty by a
migration that failed halfway still stops the app, whatever the version, and so does a release with no
migration files.

**The rule this depends on:** a migration must keep the previous release working. Add in one release and
remove or rename in a later one ("expand and contract"). Nothing enforces it; a migration that breaks it
makes going back unsafe. It covers one release back, not any number.

**Alternatives:** running the down migration on the way back needs the newer release's files and can
lose data; restoring a backup loses whatever was written since. Both stay possible by hand.

**Checked:** tests for a newer database, a dirty one and missing files; removing the version check or the
dirty check fails them. The built image, given only migrations 1 to 6 on a version 7 database, started,
answered `/readyz` and listed applications. **Not covered:** the real code of an earlier release.

### Compose split, healthcheck and dashboard filters

**Split:** the Pi already runs Prometheus and Grafana, so ours would clash on ports 9090 and 3000 and
cost memory. They are in `docker-compose.override.yml`, which Compose loads by itself, and the Pi's
`.env` sets `COMPOSE_FILE=docker-compose.yml`. Compose profiles were tried first and rejected: a
disabled service still demanded `GRAFANA_ADMIN_PASSWORD`.

**Healthcheck:** asks `/readyz`, so healthy means the app can reach its database and `up --wait` can
judge a release. Docker does not restart an unhealthy container. Each check is one request in the
metrics, every 30 seconds, and a log line only if it fails.

**Image name:** `ghcr.io/zadenova/jobtrace:${JOBTRACE_VERSION:-local}`. Tagged by commit ID rather
than pinned by digest, because CI publishes each tag once.

**Dashboard:** every query for the app's metrics filters `job="jobtrace"`, since the Pi's Prometheus is
shared, and the request panels leave out `/metrics`, `/healthz` and `/readyz`, which would drown real traffic.

**Checked:** the rendered configuration differs from before only in the app's healthcheck and image; Pi
mode needs no Grafana password; on a running stack every dashboard query returned data, and the health
command failed with the database stopped.

### Publishing the image

**What:** after the tests pass, a job on a GitHub ARM runner builds the image, starts it with Postgres
using only the main Compose file, waits for the healthcheck, asks for the home page and the
application list, and on a push to `main` publishes that image to GHCR, tagged with the commit ID.

**Why:** the Pi downloads an image that has passed the tests and started on its own architecture, and
never builds. The image that was checked is the one pushed, not a second build.

- **ARM runner** (free for public repositories) rather than cross-compiling on amd64: an earlier note
  here said ARM needed slow emulation, which was wrong for this Dockerfile. Cross-compiling would
  build it, but could not start it on ARM. The amd64 build is no longer checked in CI; a PC builds it.
- **Permissions:** the token is read-only except in this job, which may write packages. No secrets are
  added and no third-party action is used.
- **One push per commit:** an existing tag is left alone. If that check itself fails, the job would push
  again, so this is a safeguard, not a guarantee.
- **No `latest` tag:** the Pi always names a commit.
- **The push is tried up to four times**, 10, 30 and 60 seconds apart. The first two runs on GitHub
  failed with `unknown blob` after the largest layer had uploaded: Docker checks a layer right after
  uploading it, and the likely cause, not proven, is that the registry is not ready to show it yet. A
  retry inside the job sends the same image, which a re-run of the job does not, since it builds again.
  If this is not enough, the next step is to push with `skopeo`, which skips that check. The next run
  published on its first try, so the failure comes and goes and the cause stays unconfirmed.

**Checked:** on a PC (amd64), the job's commands passed, and an app with no migration files failed the
start step; `actionlint` accepts the workflow. On GitHub the ARM build, start-up check and publish
passed. **Not covered:** pulling the published image on the Pi.

### Backups

**What:** `scripts/backup.sh` takes a `pg_dump` in custom format through the Postgres container, reads it
back with `pg_restore`, renames it into `~/jobtrace-backups`, then deletes backups 8 days old or more. A
failure sends a Discord message. It runs every 3 days. `scripts/pull-backup.ps1`, run on a PC, can copy
the newest one there and keeps 3; it is optional and not in regular use, so a failed SSD would lose the
database and the backups together (accepted, 2026-12-24).

- **Dumps, not a copy of the data volume:** a dump is consistent while the database is running and can be
  restored into a newer Postgres.
- **Temporary name, then rename:** a half-written file is never mistaken for a backup.
- **Delete only after success:** if backups quietly fail for weeks, the last good one stays.
- **Every 3 days:** the app is used rarely, so at most 3 days of entries to retype is acceptable.
  Changed from nightly and 14 days (2026-12-24).
- **Delete by age on the Pi, not by count:** deploys take backups too, so keeping "the newest 3" would
  let a few deploys in one afternoon remove every older one.
- **The PC pulls the copy:** the Pi needs no way into the PC, and the PC keeps its copies if the Pi's
  folder is emptied.
- **No database password in the script:** it uses the container's own login.
- **Outside the repository:** personal data cannot be committed or end up in the public image.
- **Discord** over email and Telegram: one address to set up, and Grafana supports it for the alerts.
- **Restore into an empty database** rather than over the old one, so nothing a newer migration added is
  left behind. The current state is backed up first.

**Checked:** on a PC, a record deleted after a backup came back after the documented restore; with the
database stopped the script failed, pruned nothing and sent its message to a local stand-in. With the
database replaced by a stand-in, backups 3, 6 and 7 days old were kept and 8, 9 and 12 pruned. With `ssh`
and `scp` replaced by stand-ins, `pull-backup.ps1` kept the newest 3 and left the PC's copies alone when
listing or copying failed. On the Pi (2026-12-24), a test message reached the real Discord webhook, and a
restore removed a record added after the backup. **Not covered:** a scheduled run on the Pi, the script's
own failure message there, a copy from the real Pi, and restoring a backup from an older schema. Cron and
file permissions were checked earlier on the stand-in Pi below.

### The deploy script

**What:** `scripts/deploy.sh [commit]` downloads that commit's image, backs up, checks out the commit,
saves it as `JOBTRACE_VERSION` in `.env`, and runs `up --wait`. It never builds on the Pi.

- **Download first:** a missing image changes nothing.
- **Checkout with the image:** the Compose and config files then match the code. Loki, Tempo or Alloy
  is restarted if its config file changed, since Compose does not notice.
- **The same command goes back and redeploys:** one path to learn and to test.
- **No automatic rollback:** one user is present when deploying, and a rollback that runs by itself is
  more code to get wrong. A failed release leaves the app down until the printed command is run.
- **Refusals:** no `.env`, no `COMPOSE_FILE` in it, edited files, or a commit from before the script.
- **One function, called at the end:** bash reads a script as it goes, and the checkout replaces the
  file that is running.

**Checked:** on a PC, with a copy of the repository standing in for GitHub, another for the Pi and a
local registry for GHCR: a first deploy, an update that restarted Loki, a release that could not start,
going back with the data intact, a commit with no image, a failed backup and each refusal. **Not
covered:** the Pi, GHCR, and a release that changes the database schema.

### The Pi's Grafana

**What:** `observability/grafana/pi/datasources.yml` gives the Grafana already on the Pi three data
sources. The dashboard and its provider file are the PC's, unchanged. They are mounted from the Pi's
checkout into the existing monitoring stack, so a release updates the dashboard by itself.

- **A second data source file**, about 40 lines that repeat the PC's. The addresses, names and default
  differ. One file for both would mean renaming the PC's data sources, which its existing volume
  refuses, to save little.
- **Names start with `JobTrace`, and none is the default,** so nothing already in that Grafana changes.
  A clashing name or uid stops Grafana from starting, which the guide says to check first.
- **Its own Prometheus data source** rather than pointing the dashboard at the Pi's: the dashboard then
  refers to the same uid on both machines.

### Rehearsal on a stand-in Pi

A privileged Ubuntu container running Docker 29.8.0 and Compose 5.5.1, the Pi's versions, with copies of
its monitoring files and Grafana 13.2.1. `DEPLOY.md` was followed there step by step. A container was
needed because Docker Desktop cannot reproduce host networking with ports on `127.0.0.1`.

**Checked:** first-time setup; ports bound as documented; backups from cron, readable by their owner
only; all three data sources, every dashboard query and a log line to its trace, with the existing data
source still the default; a release changing the dashboard and a data source file; a reboot; and two
failed migrations, one that left nothing behind (version set back) and one with its own `COMMIT` that did
(backup restored). Undoing the Grafana changes leaves the three data sources behind, which is harmless.

**Not covered:** ARM, Tailscale, GHCR, a real Discord webhook, and the Pi's own Grafana database.

### Fixes from the review before the first deployment

A second review, before anything ran on the Pi.

- **`net.ipv4.ip_nonlocal_bind=1` on the Pi.** The app is published on the Tailscale address only, and
  if Docker starts before that address exists the container fails to start and is never retried. The
  setting lets Docker bind it anyway. Making Docker wait for Tailscale was the alternative: it changes
  how every container on the Pi starts, and `tailscaled` running does not mean it has its address yet.
  The cost is that a mistyped address no longer raises an error.
- **Postgres healthcheck asks over TCP** (`pg_isready -h 127.0.0.1`). On a first start the image runs
  a temporary server that listens only on its socket, and the old check could pass against it, so
  `deploy.sh` would start a backup too early.
- **Grafana's data is backed up before its Compose file is edited.** Its dashboards and users are the
  only existing data on the Pi that the setup touches. The archive keeps file ownership, so it can be
  put back as it was.
- **Do not move `~/jobtrace`:** Grafana mounts single files from it and may not start without them.

## Status order and the flow chart

Changed after using the deployed app: any order let nonsense in ("Applied, Applied", or an interview
after a rejection), and the chart drew it.

### Status order is enforced

Applied → assessment → interviews → offer → accepted. An application ends at accepted, rejected,
withdrawn or ghosted, and nothing returns to applied. Any stage can be skipped. An assessment comes
only straight after applied, once: one that a company sends between interviews is recorded as an
interview round. The table is in
`internal/db/status_order.go`, checked inside the transaction that holds the application's row lock,
so two tabs cannot both pass it. `GET /api/job-applications/{id}` returns `next_statuses`, so the page
has no copy of the rules.

**Ghosted is an ending like the others.** It is a guess that the company has gone quiet; if they
reply, the guess was wrong and the event is deleted. **Trade-off:** reopening anything means deleting
the ending, so the history does not keep "was quiet for a while" or a reversed rejection.

**Two new statuses** (migration `000008`). `assessment` (an online assessment or take-home) is a
common stage for software internships, and counting it as an interview inflated the interview rate.
`accepted` exists because "offer" meant both "still deciding" and "took it"; declining is
`withdrawn` after an offer. The previous release can still be started: it reads the new values as
text. The down migration fails while either exists, so it cannot lose one.

### The flow follows one path per application

`GetApplicationFlow` builds each application's path in Go (`flowPath`): applied, an assessment,
interviews, an offer no interview came after, then either how it ended or `waiting`. Only the latest event can end a
path, so histories written before the rules, or by the previous release, still draw and count once.
It replaced a `LAG()` query that drew every neighbouring pair of events. The ends add up to the
number of applications and match the status breakdown. **Cost:** every event is read into the app,
which is nothing for one person's job search.

**Interview rounds are one stage in the chart.** A column per round made six or more columns,
repeated "Still waiting" in each, and was hard to read. **Trade-off:** the chart no longer says who
reached round 2; each application's timeline does.

### The chart places its own nodes

Plotly's automatic layout pushed all ends to the right edge and crossed ribbons. The page now sets
every node's position, following the usual job-search Sankey: each stage's ends beside it, counts on
the labels. **Relies on:** Plotly 2.35.0 choosing the height of one application as it does today,
which `buildSankey` steers with `node.pad`; re-check the chart if Plotly is upgraded.

**Checked** in headless Chrome against demo data (31 applications) and made-up cases of 2, 24 and
325 applications, in both themes and on a 390px screen. One crossing is left, for an offer straight
after an assessment while others went on to interviews. There are no JavaScript tests; `flowPath` and the status table are tested in Go.

### Updating an application

The status dropdown became one button per allowed status, worded as what happened, so the choices are
visible and nobody has to translate an event into a status name. A click only selects, and "Add
update" saves. They are native radio buttons drawn as buttons, so the keyboard and the `required`
check need no code. Removing the latest update is called "Undo", which is what it is used for. The
chart can be saved as a PNG with Plotly's own export, so no new dependency.

**An update's notes and date can be edited** (`PATCH .../events/{event_id}`), because notes are often
written after the event, and removing later updates to reach an earlier one lost work. The date must
stay between its neighbours, checked under the same row lock as adding, so the history order, the
round numbers and the current status cannot change. The status cannot be edited: that would need
every later step rechecked. The "Applied" event is refused, since `applied_at` on the application
moves it.

## Observability after the first deployment

Using the Pi showed three gaps: health checks buried the real requests, there was no way to filter
logs by route, and the dashboard was a row of per-second rates that one person's traffic barely moves.

- **Successful health checks and metrics scrapes are not logged.** Failed ones are, and all are still
  counted in the metrics.
- **`route` is logged and is a Loki label.** It is the pattern (`GET /api/job-applications/{id}`), not
  the path, so there are about fifteen values and Grafana lists them as filters. `request_id` and
  `path` stay in the line: as labels each value would start a new stream.
- **`http_server_errors_total`** counts 5xx answers, probes excluded, and has no labels so it exists at
  0 from the start. A per-route series appears with its first request, so `increase()` missed the
  first error. It is what the dashboard tile and the coming alert use.
- **`database_ready` is a gauge** set by each readiness check. The tile first counted failed checks,
  which said "OK" with Postgres stopped: a counter records that something happened, a gauge says how
  things are now.
- **Request counts, the p95 tile and the per-route table are read from the logs.** `increase()`
  cannot see what a series counted before it was first scraped, so 12 new applications showed as 0
  after a start. The logs have one line per request, with its exact duration. They leave out: requests
  from before this release (no `route` label), requests older than the 7 days Loki keeps, a response
  cut off by a panic (it logs the panic, not a request line) and `/api/` requests that match no route.
  Server errors and the latency chart stay on Prometheus metrics; the chart cannot show above 2.5 s,
  the largest bucket.
- **Loki logs warnings and errors only.** At `info` it logs each query, Alloy stores those lines back
  in Loki, and one open dashboard wrote thousands of them.
- **Memory is shown as a share of each limit**, because the app near its 64 MiB would barely move on
  an axis that also holds Alloy near 384 MiB. The limits are written into the two queries, so change
  them together with `docker-compose.yml`.
- **Prometheus scrapes Alloy** (`localhost:12345` on the Pi, whose Prometheus is on the host network,
  so no new port). Once health checks are not logged, a quiet app logs nothing, so "no log lines"
  cannot mean "logging is broken"; "Alloy is down or dropping lines" can. Three metrics are kept.
- **The dashboard** reads top to bottom: is it working (app, database, log collector, requests, errors,
  p95), traffic and speed (by result, over time, per route), database and memory, then logs. It shows
  counts over the selected range (24 hours by default) rather than rates per second. The p95 and
  request numbers cover `/api/` only, so page files do not flatter them. p99 and the average wait for
  a connection were dropped: too few requests for either to mean anything.
- **The log panel shows one short line per request.** The "Open trace" pattern was widened to match
  `trace_id=` as well as the JSON field, so the link still works on it.

## Alerts

Two Grafana alerts to Discord: the app not answering (`up == 0`) and the app unable to reach its
database (`database_ready == 0`), each for 2 minutes. Both mean the app cannot be used.

- **Only two, by choice.** A server-error count and a log collector alert were planned and dropped
  (2026-12-24): with one user, errors are seen while using the app, and the dashboard shows the
  collector.
- **Grafana, not Alertmanager:** the Pi already runs Grafana, so there is no new service.
- **Each rule names its contact point.** Provisioning a notification policy replaces the whole tree,
  which on the Pi's shared Grafana would wipe settings that are not JobTrace's.
- **A repeat every 7 days**, not Grafana's default of 4 hours, so a problem left alone does not fill
  the channel.
- **App down also fires when Grafana cannot read the value** (`noDataState` and `execErrState`
  `Alerting`): it cannot be said that the app is up. **Database down keeps its last state** instead,
  so that with the app stopped it neither fires nor claims the database is fixed.
- **The webhook is an environment variable** Grafana reads, `JOBTRACE_DISCORD_WEBHOOK_URL`, so the
  file in the repository holds no secret.
- **Not covered:** the Pi being off or offline, since Prometheus and Grafana are on it, and a backup
  that never runs.

**Checked:** on a PC with the Pi's Grafana version, 45 seconds of downtime sent nothing, and stopping the
app or the database sent one message and one more on recovery. On the Pi (2026-12-24), stopping the app
sent both messages to Discord. **Not covered:** the database alert on the Pi, and a repeat after 7 days.

## Kubernetes on the PC

A small first version (2026-12-30), for learning; the files and commands are in `k8s/`.

- **k3s through k3d.** k3s is what the Pi would run, and k3d starts it inside Docker, so the PC
  needs no virtual machine and the cluster is thrown away with one command.
- **The API and the app are published on 127.0.0.1 only.** k3d's default publishes the API on every
  interface, and the address it wrote for `kubectl` did not answer on this PC.
- **A StatefulSet for Postgres, a Deployment for the app.** Postgres needs the same disk back; the
  app keeps nothing, so any Pod can replace another.
- **The password is a Secret created by command**, so no file holds it. A Secret is only
  base64-encoded in the cluster unless encryption is switched on, so it keeps the password out of
  the repository, not away from a cluster administrator.
- **Readiness asks the database, liveness does not**, as with the endpoints themselves: restarting
  the app cannot fix Postgres. The cost: with the database down, no app Pod receives traffic.
- **A 3 second limit on new database connections** (`PGCONNECT_TIMEOUT`, read by `lib/pq`). Without
  it, deleting `postgres-0` under load left the app hung for up to about 70 seconds: its connections
  were still dialing the old Pod's address and filled the pool.
- **A startup probe**, because migrations run before the app listens. Without it the liveness probe
  restarts the app after about 30 seconds and can leave a migration half done.
- **No failed requests during a release** needs `maxUnavailable: 0`, a readiness probe and a 5 second
  `preStop` sleep, which lets the Service stop sending requests before the app begins to shut down.
- **A NodePort, not an Ingress**: one app and one port need no router. Traefik is switched off.
- **The image is built locally and imported**, because the published one is ARM64 only.
- **No observability stack in the cluster**, and tracing is off (`OTEL_TRACES_SAMPLER=always_off`).
- **The app does not wait for Postgres to start.** On a fresh cluster it exits and is restarted until
  the database answers.

**Checked:** from an empty cluster with the documented commands; a release and a rollback under about
100 requests a second with none failed; a release with a wrong database address, which crash-looped
while the old Pods served; and deleting an app Pod and the database Pod, after which the saved row was
still there. With the two settings above: six database Pod deletions under load each recovered in 7 to
12 seconds (requests fail while the one database is away), and a release with a 60 second migration
finished without a restart. **Not done:** a backup and restore, and a CI check.
