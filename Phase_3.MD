# Phase 3 Plan

Sequencing for M3 (observability) and the work that follows it. Not fixed — expect this
to change if scope expands or contracts, or a new design decision changes the shape of a
later step.

## Order of work

1. **Prometheus + Grafana** — expose `/metrics`, stand up both containers, first real
   dashboard. Paired together as one checkpoint since Prometheus alone has no real UI
   worth using; Grafana is what makes the metrics useful.

2. **Loki** — ship the app's `slog` logs to it via **Grafana Alloy** (the log-shipping
   agent; originally planned as Promtail, swapped out after Promtail's EOL). Switch the
   app's log output to JSON so Alloy can parse fields into Loki labels, then add Loki as
   a second Grafana datasource. `request_id` is the queryable correlation field for now (a field in the JSON body,
   not a Loki label; see `DESIGN_DECISIONS.md`);
   `trace_id`/`span_id` correlation is deferred to checkpoint 3, once real spans exist.
   No changes needed to checkpoint 1's Prometheus/Grafana pieces.

3. **OTel + Tempo** — instrument the app with spans, stand up Tempo, add as a third
   Grafana datasource. Paired together since neither produces anything visible alone —
   instrumentation with nowhere to send spans, or a trace store with nothing sent to it,
   are both dead ends on their own. This step will need `context.Context` added to
   `internal/db` function signatures and a switch to `QueryContext`/`ExecContext` — a
   real, multi-file change to flag properly when we get there, not decide silently.

**M3 is done once all three checkpoints above work end to end.**

4. **Frontend** — build per `frontend.md`, so the project is actually usable
   day to day. Real personal usage from here on generates real traffic through the
   observability stack built in steps 1-3, instead of relying on synthetic filler.

5. **Synthetic load generator** — deliberately last. Targets a separate database
   (e.g. `jobtrace_demo`), never the real `jobtrace` database — its only purpose is
   producing realistic-looking dashboard/demo traffic, not real usage. Building it last
   means it's a polish/demo tool on top of a project that already works, not something
   needed just to see the dashboards populated.

## To discuss: what the Prometheus and Grafana dashboards should show

Checkpoint 1 stood the stack up with a first dashboard, but the choice of what to measure
and display was never really worked through. This is a discussion-and-learning item, not a
build task: talk it through first (what each metric tells you and which questions a
dashboard should answer), then decide, then build. Best settled before M3 is called done,
since the dashboards are its visible payoff, and worth revisiting once Tempo exists so the
metrics and traces complement each other.

**What exists today**
- The app exposes `http_requests_total{route,status}` and
  `http_request_duration_seconds{route}` (a histogram), plus the Go runtime and process
  metrics that `promhttp` registers by default.
- `observability/grafana/dashboards/jobtrace-overview.json` has four panels: rate per route,
  error rate, p95 latency, overall request rate.
- Nothing is exposed about the database pool, and no dashboard panel uses Loki yet.

**Questions to work through**
- What should the dashboard answer at a glance: is it up, is it slow, is it erroring?
  (the RED method: rate, errors, duration) And what belongs on a second, "why" level?
- Which latency views are worth having: p50 and p99 beside p95, per route, or a heatmap of
  the histogram? Are the default histogram buckets right for a service this fast?
- Saturation and resources: DB pool usage (`db.Stats()` is not exposed yet), goroutines and
  memory. This matters on a 4GB Pi shared with another project.
- Business metrics: applications by status, events logged per day. Worth it, or noise?
- Should logs appear on the same dashboard (a Loki panel of recent errors, linked by
  `request_id`) and, later, traces?
- Host-level: the Pi already runs node exporter, so should its CPU, memory and disk show up
  here?
- Alerting: are any rules worth writing for a single-user tool, or is that overkill?
- Dashboard as code: keep it as provisioned JSON in the repo (as now), and how to keep the
  JSON readable and reviewable.
- Which of these can be judged only with realistic traffic, which is what the load
  generator is for?

## Note on `CLAUDE.md`

`CLAUDE.md`'s M3 description currently lists the load generator as part of M3 itself.
This plan deliberately pulls it out and pushes it past the frontend — worth reconciling
in `CLAUDE.md` at some point, flagging rather than silently leaving the two documents
disagreeing.
