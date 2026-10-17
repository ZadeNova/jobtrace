# Phase 3 Plan

Sequencing for M3 (observability) and the work that follows it. Not fixed — expect this
to change if scope expands or contracts, or a new design decision changes the shape of a
later step.

## Order of work

1. **Prometheus + Grafana** (done) — expose `/metrics`, stand up both containers, first real
   dashboard. Paired together as one checkpoint since Prometheus alone has no real UI
   worth using; Grafana is what makes the metrics useful.

2. **Loki** (done) — ship the app's `slog` logs to it via **Grafana Alloy** (the log-shipping
   agent; originally planned as Promtail, swapped out after Promtail's EOL). Switch the
   app's log output to JSON so Alloy can parse fields into Loki labels, then add Loki as
   a second Grafana datasource. `request_id` is the queryable correlation field for now (a field in the JSON body,
   not a Loki label; see `DESIGN_DECISIONS.md`);
   `trace_id`/`span_id` correlation is deferred to checkpoint 3, once real spans exist.
   No changes needed to checkpoint 1's Prometheus/Grafana pieces.

3. **OTel + Tempo** (done) — instrument the app with spans, stand up Tempo, add as a
   third Grafana datasource. Paired together since neither produces anything visible alone —
   instrumentation with nowhere to send spans, or a trace store with nothing sent to it,
   are both dead ends on their own. Done: `context.Context` is the first parameter of every
   `internal/db` function; the OTel SDK and `otelhttp` start a span per `/api/` request and
   `otelsql` adds a child span per query; Tempo 3.0.4 runs in Compose and Grafana has it as a
   datasource, so a request shows up as a trace; log lines carry `trace_id` and `span_id`
   through a `slog` handler, and spans carry the `request_id`; in Grafana a log line has an
   "Open trace" link and a span has a "Related logs" button.

**M3 is done once all three checkpoints above work end to end. They do.**

4. **Frontend** (done) — build per `frontend.md`, so the project is actually usable
   day to day. Real personal usage from here on generates real traffic through the
   observability stack built in steps 1-3, instead of relying on synthetic filler.

5. **Synthetic load generator** — deliberately last. Targets a separate database
   (e.g. `jobtrace_demo`), never the real `jobtrace` database — its only purpose is
   producing realistic-looking dashboard/demo traffic, not real usage. Building it last
   means it's a polish/demo tool on top of a project that already works, not something
   needed just to see the dashboards populated. Every API request costs about 1.3 KB of trace
   on disk, so for a load run set `OTEL_TRACES_SAMPLER=parentbased_traceidratio` and
   `OTEL_TRACES_SAMPLER_ARG=0.1` on the app; logs and metrics need no change (see
   `DESIGN_DECISIONS.md`).

## What the Prometheus and Grafana dashboards show

Settled while finishing checkpoint 1; the reasoning is in `DESIGN_DECISIONS.md`.

**On the dashboard** (`observability/grafana/dashboards/jobtrace-overview.json`)
- Rate, errors and duration (RED): request rate per route and overall, the error rate
  (green below 1%, orange from 1%, red from 5%), p95 per route, and p50/p95/p99 across all
  routes.
- Pool saturation: connections in use against the cap of 3, waits per second and average
  wait, from `db.Stats()` via the `go_sql_*` metrics.
- Recent errors: a Loki panel of `ERROR` lines and requests that ended in a 5xx.
- The latency histogram's buckets run from 1ms to 2.5s. The defaults started at 5ms, which
  put nearly every request in the first bucket.

**Left out for now**
- Business metrics (applications by status, events per day), heatmaps, and the Pi's node
  exporter panels: noise for a single-user tool, or not needed until the Pi deploy.
- The dashboard stays as provisioned JSON in the repo. It is Grafana's v2 schema, which is
  verbose, so the new panels were added with a script instead of by hand.

**Still open**
- Alerting: are any rules worth writing for a single-user tool, or is that overkill?
- Revisit once Tempo exists, so the metrics and traces complement each other, and once the
  load generator produces realistic traffic. At personal-use traffic a 5-minute p99 rests
  on very few requests.
