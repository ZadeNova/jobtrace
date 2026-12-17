# JobTrace

A job application tracker I built for fun, to learn the basics.

I wanted to see how a Go backend is put together, and how observability works: what
metrics, logs and traces are, and what tools people use for them. A job tracker gave me
something small enough to finish and real enough to use.

You can add applications, log status changes over time (interview rounds, offer, rejected,
withdrawn, ghosted), filter the list, and open a stats page with a Sankey diagram of how
applications moved between stages.

It has some downsides. It's a single-user app with no accounts, since doing multi-user
properly would be overkill for something I'm building to learn. There's also no
concurrency in it, and that's what Go is best at. And Postgres plus this much monitoring
is more than one user needs, but that was the point.

## What's in it

Go with only `net/http`, Postgres through `database/sql`, and a frontend in plain
HTML, CSS and JavaScript with Alpine.js and Plotly. No build step, no Node. It all runs
in Docker Compose.

For observability there's Prometheus for metrics, JSON logs that Alloy ships to Loki, and
Grafana on top. Traces (OpenTelemetry and Tempo) are in too: each API request becomes a trace,
its log lines carry the trace ID, and Grafana links a log line to its trace and back.

Why I picked things the way I did is in [DESIGN_DECISIONS.md](DESIGN_DECISIONS.md).

## Not finished

Alerts (the dashboards show request rate, errors, latency, database pool use and recent
errors, but nothing warns me when something breaks), and putting it on the Raspberry Pi I
want to run it on.
[code_review_fixes.md](code_review_fixes.md) and [TODO_FIXES.MD](TODO_FIXES.MD) list the rough
edges and the order I'm fixing them in. [Phase_3.MD](Phase_3.MD) records how the observability
work was sequenced.

## Running it

You need Docker.

```
cp .env.example .env
```

Open `.env` and type a password for `POSTGRES_PASSWORD` (the database) and for
`GRAFANA_ADMIN_PASSWORD` (the Grafana login, user `admin`). There are no default passwords:
`docker compose` refuses to start while either is empty. A password containing `$` or `#`
must be in single quotes, for example `POSTGRES_PASSWORD='my$pass#1'`, and cannot contain a
single quote itself. `.env` is not committed.

```
docker compose up -d --build
```

Then open http://localhost:8081. Grafana is on port 3000, Prometheus on 9090 and Alloy's debug UI
on 12345. Only the app's port can be reached from another machine, and only at the address in
`APP_BIND_ADDRESS` in `.env` (`127.0.0.1` by default, so only this machine). On the Raspberry Pi,
set it to the Pi's Tailscale address; every other port stays on `127.0.0.1`.
`docker/seed-dev.sql` has example data for a separate demo database, and the comment at
the top says how to use it.

### Changing a password later

Postgres reads its password only when it first creates its data volume, and Grafana only the
first time it starts, so editing `.env` afterwards changes nothing by itself. Change it inside
the service first, then update `.env` and recreate the containers:

```
docker compose exec postgres psql -U jobtrace -d jobtrace -c "ALTER USER jobtrace PASSWORD 'new-password'"
docker compose exec grafana grafana cli admin reset-admin-password 'new-password'
# edit .env, then:
docker compose up -d
```

(A single quote in the Postgres password has to be doubled inside the SQL string.)

## Tests

They use a real Postgres:

```
docker compose up -d postgres
go test -race -p 1 ./...
```

The test database (`jobtrace_test`) is created the first time Postgres makes its data volume. If you
already had a volume from before that, create it once with
`docker compose exec postgres psql -U jobtrace -c "CREATE DATABASE jobtrace_test"`.

`-p 1` runs one package at a time. They share a database and some tests compare row
counts, so running them together makes them flaky.

The UI is described in [frontend.md](frontend.md) and [design.md](design.md).
