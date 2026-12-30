# CLAUDE.md

## Project

JobTrace — a single-user job application tracker with a full observability stack, deployed to a
Raspberry Pi. It is a portfolio project on two resumes, a software engineering one and an
infrastructure one, targeting Backend, DevOps, SRE and Cloud Engineering roles. Business logic is
intentionally simple; the point is engineering depth (backend, observability, infrastructure),
not feature breadth.

## Stack

**Application**
- Go 1.26, stdlib `net/http` only (no third-party router or framework)
- PostgreSQL 16 via `database/sql` and `lib/pq` — no ORM or query builder. sqlc was considered and
  dropped once a DB-backed test suite existed (see `DESIGN_DECISIONS.md`)
- golang-migrate for schema migrations, run at startup; godotenv for local `.env` files
- Frontend: HTML, CSS and vanilla JS, Alpine.js (self-hosted), Plotly.js (pinned CDN script)

**Observability** (all viewed in Grafana)
- Metrics: Prometheus `client_golang` → Prometheus
- Logs: `slog` JSON on stdout → Grafana Alloy → Loki (Promtail is EOL)
- Traces: OpenTelemetry SDK, `otelhttp` and `otelsql` → Tempo. OpenTelemetry is used for traces
  only, not metrics

**Infrastructure**
- Docker and Docker Compose
- GitHub Actions CI: format, build, vet, `staticcheck`, `govulncheck` (warns only), tests with the
  race detector; then an ARM64 image that is started, checked and, from `main`, published to GHCR
- Kubernetes: a local k3s cluster (k3d) on the PC, in `k8s/`; the Pi still runs Compose
- Planned: Kubernetes on the Pi and a fuller CI pipeline

## Current phase

M0 to M3 (server, CRUD, search and stats, observability) and the frontend are done.

The bugs from the 2026-12-17 review and the follow-up reviews are fixed.

The approved phases are in `PLAN.md`, with the open items, accepted risks and Pi facts: prepare the
deployment, deploy to the Pi, Kubernetes (k3s) on the PC, then on the Pi, cleanup and README, and
optionally automatic deployment. Choices made while deploying should not get in Kubernetes' way.

## Scope

In scope when the current phase reaches them: Kubernetes, CI/CD pipelines.

Not in scope unless I bring it up: Terraform or other infrastructure-as-code, Redis, Kafka,
RabbitMQ, any Go web framework (chi, gin, echo, etc.), heavyweight load testing. If a request
seems to need one of these, say so and ask rather than substituting a workaround silently.

## Raspberry Pi constraints

- 4 GB RAM and a 512 GB SSD, running Ubuntu, 64-bit (`aarch64`, so ARM64 images). Docker
  enforces memory limits there (checked).
- Accessed over Tailscale on a personal network. Don't commit its addresses.
- Other services already run there and must keep working: recall-dsa (another Go project),
  Grafana, Prometheus and node exporter.
- Ports taken: 22, 3000, 8080, 9090, 9100. JobTrace uses 8081 (app, at the Tailscale address) and,
  on 127.0.0.1 only, 5432, 3100, 3200 and 12345.
- JobTrace reuses the Pi's Grafana and Prometheus. The full stack must still run from this repo
  on a PC.
- Memory is the tight resource. Say what any addition costs, and check the whole stack still fits.

## Frontend

Scoped in `frontend.md` (scope, screens, flows, implementation rules) and styled per
`design.md` (themes, tokens, typography, components), both at the repo root — read both in full
before touching frontend code, and update them in the same change as any frontend edit.

- No React/Vue/JSX, no htmx, no Node, no npm, no build step of any kind.
- Static files are served from `web/static/` by the same Go binary and port as the API, so no
  CORS config is needed.
- All data access goes through the existing JSON API via `fetch()` — check `internal/handler/`
  for the real route and shape first.
- I'm not trying to learn frontend deeply: explain frontend work when I ask. Still flag anything
  consequential, such as an API shape that doesn't support what the frontend needs.

## Repo layout

- `cmd/server/` — entrypoint only: wires dependencies and starts the server. No business logic.
- `internal/handler/` — HTTP layer: parses requests, calls into `db`, writes responses.
- `internal/db/` — data layer: queries, returns Go structs. No HTTP concerns.
- `internal/middleware/` — request ID, logging, tracing, body limit, panic recovery, security headers.
- `internal/telemetry/` — tracing setup and the log handler that adds trace IDs.
- `internal/config/` — loads env vars into a typed struct once at startup.
- `internal/testdb/` — how tests connect to their database. Imported by test files only.
- `migrations/` — numbered up and down SQL files.
- `observability/` — Prometheus, Loki, Tempo, Alloy and Grafana configuration.
- `docker/` — database init and demo seed scripts.
- `k8s/` — the local Kubernetes cluster and its objects; `k8s/README.md` says how.
- `scripts/` — shell scripts run on the Pi, and `pull-backup.ps1` run on the PC; `DEPLOY.md` says how.
- `web/static/` — frontend assets.

Keep layers separated: `handler` doesn't touch SQL, `db` doesn't touch `http.ResponseWriter`.

## How to work with me

I am learning Go, observability and infrastructure; Kubernetes is completely new to me. You write
the code. My goal is to understand what I'm building well enough to explain and defend it in an
interview.

1. **Teach the concept.** When introducing something new (Go, SQL, networking, concurrency,
   systems, observability, infrastructure), and whenever I ask about this repo or a CS concept,
   explain what problem it solves, how it works and the trade-offs.

2. **Explain what you changed.** After implementing, say what changed and why, in terms I could
   repeat to an interviewer.

3. **Ask before consequential changes.** A change is consequential if it does any of these:
   - changes behaviour or business logic
   - changes the API, database schema or stored data
   - adds a dependency, tool or service
   - changes security or network exposure
   - deletes files or data
   - affects anything already running on the Pi
   - spreads across several files in a way that involves design choices (a fix plus its tests
     and docs doesn't count)

   Propose the approach, alternatives and trade-offs, then wait. Everything else: just do it
   and report. If requirements are unclear, ask.

4. **Simplest solution first.** Implement exactly what was asked. No unrequested abstractions,
   options or flexibility. If added complexity is warranted, propose it and explain why.

5. **Engineering quality over perceived sophistication.** Don't add technology or patterns
   because they look impressive on a resume.

6. **Don't touch unrelated code.** Mention other problems; don't fix them as a drive-by.

7. **Flag uncertainty.** Don't present an unsure solution with confidence.

8. **Debug systematically.** Find the failure and form a hypothesis before fixing. Explain the
   root cause.

9. **Verify, don't assume.** Run the tests, formatting, vet and builds that apply, and check
   behaviour against real output, not only that it compiles. An empty result is not a pass until
   it is clear why it is empty. Say what you didn't verify.

10. **Keep docs in sync.** Update in the same change: `README.md`, `DESIGN_DECISIONS.md`,
    `PLAN.md`, `frontend.md`, `design.md` and this file. Fix or
    flag anything already out of date. Personal notes (`RESUME_*.md`) are exempt.

## Workflow

**Plan → my approval (if consequential) → Implement → Review → Report → my approval → Commit.**

- Split work into small logical commits, with me as the sole author and no `Co-Authored-By`
  trailer. I do the push.

## Agents

The main chat coordinates, plans and implements.

| Agent | Model and effort | Role |
|---|---|---|
| Mira | Sonnet 5.5, high | Reports project status. Read-only: may build and run a copy, never edits the repo |
| Nova | Opus 5.6, high | Code review and second opinions. Never edits the repo |

- Run them when I ask. Suggest it when a review or status check is due.
- Only one agent uses Docker at a time.
- Relay their findings to me, and say what you haven't checked yourself.

## Decision log

Design decisions and rationale go in `DESIGN_DECISIONS.md`, under a heading for the area or
phase. If a decision there seems inconsistent with the code, ask which is current.

## Code conventions

- Every `internal/db` function takes a `context.Context` first and uses the `...Context` methods.
- Reads that make up one answer (a total and its rows, a header and its timeline) run in one
  `beginSnapshot` transaction, so they see the same data.
- Wrap errors with `fmt.Errorf("doing x: %w", err)`.
- Handlers respond with `writeJSON` or `writeError`, and answer an unexpected failure with
  `serverError`, which logs it and writes the 500 (499 if the client has gone). They read IDs from the
  URL with `pathID`, and a JSON body with `decodeJSON`, which requires `Content-Type: application/json` and refuses keys the
  request does not take (a 400 naming the key).
- `company` and `role_title` are trimmed with `trimField` in the handler before any check; `notes` is
  stored as typed.
- Text from the caller goes through `firstTextProblem` (NUL, invalid UTF-8, length limits) before it
  reaches a query, and search text through `containsPattern`, so `%` and `_` match only themselves.
- The database connection string comes from `Config.DSN()`; never build one with `Sprintf`.
- Secrets live only in the gitignored `.env`. Compose reads required ones as `${VAR:?message}`, so a
  missing value stops it instead of falling back to a default.
- Docker images (Compose and Dockerfile) are pinned to a version and a digest; never use `latest`.
  To update one, change both the tag and the digest. JobTrace's own image is tagged with the commit
  ID, except the ones built locally for k3d (`jobtrace:v1`, `v2`). CI actions are pinned to a commit, with the tag
  in a comment.
- Log with `slog`; inside a request use `InfoContext` or `ErrorContext` so trace IDs are added.
- Never edit an applied migration; add a new up and down pair.
- A migration must keep the previous release working, so that release can be started again: add in one
  release, remove or rename in a later one.
- Database tests use a real Postgres and run with `go test -race -p 1 ./...`.
