# JobTrace

A job application tracker I built for fun, to learn the basics.

I wanted to see how a Go backend is put together, and how observability works: what
metrics, logs and traces are, and what tools people use for them. A job tracker gave me
something small enough to finish and real enough to use.

You can add applications, log status changes over time (assessment, interview rounds, offer,
accepted, rejected, withdrawn, ghosted), filter the list, and open a stats page with a Sankey diagram of how
applications moved between stages.

It has some downsides. It's a single-user app with no accounts, since doing multi-user
properly would be overkill for something I'm building to learn. Concurrency is light: Go
serves every request in its own goroutine, so requests do run in parallel, but the one real
shared-state problem is numbering an application's interview rounds, which a database row
lock handles (a test sends 10 requests at once). And Postgres plus this much monitoring is
more than one user needs, but that was the point.

## What's in it

Go with only `net/http`, Postgres through `database/sql`, and a frontend in plain
HTML, CSS and JavaScript with Alpine.js and Plotly. No build step, no Node. It all runs
in Docker Compose.

For observability there's Prometheus for metrics, JSON logs that Alloy ships to Loki, and
Grafana on top. Traces (OpenTelemetry and Tempo) are in too: each API request becomes a trace,
its log lines carry the trace ID, and Grafana links a log line to its trace and back.

Why I picked things the way I did is in [DESIGN_DECISIONS.md](DESIGN_DECISIONS.md).

## Not finished

It runs on my Raspberry Pi, but two things are missing there: alerts (the dashboard shows
whether it is up, traffic, errors, latency, database connections, memory and logs, but nothing
warns me when something breaks) and scheduled backups.
[PLAN.md](PLAN.md) lists what comes next, the open items and the risks I have accepted.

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

Compose also reads `docker-compose.override.yml`, which adds Prometheus and Grafana. The Pi already
runs both, so its `.env` sets `COMPOSE_FILE=docker-compose.yml` to leave them out.
`docker/seed-dev.sql` has example data for a separate demo database, and the comment at
the top says how to use it.

### Alloy's debug UI

Alloy is the agent that reads the containers' logs and sends them to Loki. Its UI shows the
pipeline as a graph: the containers it found, whether each stage is healthy, and whether pushing
to Loki is failing. Open it when logs stop appearing in Grafana; `docker logs jobtrace-alloy` is
the quick alternative.

It is published on `127.0.0.1:12345` only, so it is not reachable from other machines, Tailscale
included. On the machine running the stack, open http://localhost:12345. On the Raspberry Pi, open
a tunnel from your PC and then browse to the same address on the PC:

```
ssh -L 12345:localhost:12345 <pi-user>@<pi-hostname-or-tailscale-address>
```

Then open http://localhost:12345 and use "Graph" to see the components. Close the tunnel with
Ctrl+C. If port 12345 is busy on your PC, use another local port, for example
`-L 22345:localhost:12345`, and open that one.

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

The tests connect to `localhost`. To use a database somewhere else (another container or
machine), set `TEST_POSTGRES_HOST`. Each package empties the test database when it starts.

`-p 1` runs one package at a time. They share a database and some tests compare row
counts, so running them together makes them flaky.

The UI is described in [frontend.md](frontend.md) and [design.md](design.md).
