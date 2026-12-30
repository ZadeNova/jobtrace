# JobTrace

A job application tracker that runs on a Raspberry Pi at home, with metrics, logs, traces,
alerts and backups around it.

![The Grafana dashboard](docs/images/dashboard.png)

I made this for fun and because I was curious. I wanted to understand how a Go backend is put
together and how observability works in practice: what metrics, logs and traces are, and what
they tell you once an app is running. I also used it to try Alpine.js, which was new to me. A
job tracker is small enough to finish and real enough to use, so the app itself is simple on
purpose.

## The app

You add applications, record what happens to each one (assessment, interview rounds, offer,
accepted, rejected, withdrawn, ghosted), filter the list, and see a Sankey chart of how they
moved between stages.

![The stats page: 121 applications and how far they got](docs/images/app.png)

![One application's timeline, at its second interview](docs/images/google.png)

## Why these tools

**The app**

- **Go:** it compiles to a single binary, so the image is small and easy to run on a Pi, and I
  wanted to get to know it. I didn't use Rust because this app mostly waits on its database, so
  Rust's extra speed and control wouldn't pay for the steeper learning curve.
- **Only `net/http`:** Go's own router matches methods and path parameters, which is all this
  API needs, and without a framework I can see how requests are handled.
- **Postgres:** SQLite would have been enough for one user. I wanted to work with a real
  database server, the kind most backends use.
- **`database/sql`, no ORM:** the SQL is written out in full, so no library hides what runs. I
  considered sqlc, but tests against a real database already catch the mistakes it would have.
- **Alpine.js, not React:** frontend isn't what I set out to learn, and this needs no Node and
  no build step.
- **Plotly:** it draws Sankey charts.

**Watching it**

- **Prometheus and Grafana:** widely used, and the Pi already ran both.
- **Loki:** it indexes a few labels instead of every word, so it needs far less than
  Elasticsearch. That matters on 4 GB of memory.
- **Alloy:** it collects the logs. Promtail, the usual choice before, is no longer supported.
- **OpenTelemetry and Tempo:** OpenTelemetry is the vendor-neutral standard for traces, and
  Tempo shows them in the same Grafana. Metrics use Prometheus's own library.

**Running it**

- **Docker Compose:** one machine and one command. This is what runs on the Pi. A local Kubernetes setup is in [k8s/](k8s/).
- **GitHub Actions:** the code already lives on GitHub.
- **Tailscale:** I can reach the app from my own devices without opening it to the internet.

## How it fits together

```mermaid
flowchart LR
    browser[Browser] --> app[Go app]
    app --> db[(Postgres)]
    app -- metrics --> prom[Prometheus]
    app -- logs --> alloy[Alloy] --> loki[Loki]
    app -- traces --> tempo[Tempo]
    prom --> grafana[Grafana]
    loki --> grafana
    tempo --> grafana
    grafana -- alerts --> discord[Discord]
```

Every API request becomes a trace, its log lines carry the trace ID, and Grafana links a log
line to its trace and back.

![Database, memory and log panels on the dashboard](docs/images/dashboard-logs.png)

## Running on the Pi

- **Releases:** GitHub Actions runs the checks and tests, builds an ARM64 image, starts it to
  make sure it works, and publishes it. On the Pi, one script downloads it, backs up the
  database, starts it and waits until it is healthy.
- **Backups:** every 3 days, with a Discord message if one fails. I have tested restoring one.
- **Alerts:** a Discord message when the app or its database is down for about 2 minutes, and
  another when it is fixed.
- **Access:** over Tailscale only. The Pi runs other things too, so JobTrace shares its
  Grafana and Prometheus, and each of its containers has a memory limit.

The full steps are in [DEPLOY.md](DEPLOY.md).

## How I used AI

I used Claude Code, Anthropic's coding tool. Claude wrote the code, reviewed it and drafted the
documentation, including this page. I chose what to build, approved changes before they went in,
asked it to explain what I didn't understand, and ran the deployment on the Pi.

## What it doesn't do

- There are no accounts or login. It is for one person, and access is limited by the network.
- The backups are on the same drive as the database.
- It is more monitoring than one user needs. That was the point.
- With one user there is very little traffic, so the metrics, logs and traces never have much to
  show.

## Future plans

**Kubernetes.** JobTrace runs on a local k3s cluster on my PC ([k8s/](k8s/)), with health probes,
resource limits, a Secret, and rolling updates with rollback. Moving the Pi to k3s would come
next.

**An AIOps project.** I am curious whether software can notice that something has broken and
work out why, using metrics, logs and traces. JobTrace can't answer that: one user makes too
little traffic, and the app is too simple to fail in interesting ways. It also never needed
Redis or a queue, which I want to learn. So the new project will have a backend with both, which
I can put under load and break on purpose (chaos engineering).

[PLAN.md](PLAN.md) has what is left here, and [DESIGN_DECISIONS.md](DESIGN_DECISIONS.md)
explains why things are the way they are.

## Run it yourself

You need Docker.

```
cp .env.example .env
```

Open `.env` and set `POSTGRES_PASSWORD` and `GRAFANA_ADMIN_PASSWORD`. Then:

```
docker compose up -d --build
```

The app is at http://localhost:8081 and Grafana at http://localhost:3000 (user `admin`).

To run the tests, which use a real Postgres:

```
docker compose up -d postgres
go test -race -p 1 ./...
```

The tests empty the `jobtrace_test` database, and `-p 1` stops packages sharing it at the same
time. `docker/seed-dev.sql` has example data for a separate demo database, and the comment at
the top says how to use it. The UI is described in [frontend.md](frontend.md) and
[design.md](design.md).
