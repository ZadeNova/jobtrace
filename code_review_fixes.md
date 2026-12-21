# Code review fixes

Plan for the issues from the full review on 2026-12-17 (commit `9c6a357`). Security and
reliability are tracked here; the other categories are in [TODO_FIXES.MD](TODO_FIXES.MD).

Status: **Done** (implemented; committed once checked) · **Agreed** (will do) · **Accepted risk**
(not fixing) · **Discuss** (details open) · **Open** (not decided yet)

## Order of work

1. Fix most of the bugs, in small increments, each committed and checked on its own.
2. Review the codebase again.
3. Fix what that review finds.
4. Then either deploy, or do the enhancements first (Kubernetes and other infra/SWE work).

## Setup decisions

- Access over Tailscale, on a personal network.
- Pi: 64-bit (aarch64), 4 GB RAM, 512 GB SSD. It already runs Grafana, Prometheus, node exporter and
  recall-dsa (another Go project).
- Ports already taken on the Pi: 8080 (recall-dsa, bound to the Tailscale address only), 3000
  (Grafana), 9090 (Prometheus), 9100 (node exporter). JobTrace must not use these.
- On the Pi, JobTrace reuses the existing Grafana and Prometheus. The full stack stays runnable
  from this repo on a PC, and the scrape job, data sources and dashboard stay as files in the repo.
- SEC1 addresses: app on port 8081 at the Tailscale address (`APP_BIND_ADDRESS` in `.env`,
  localhost by default); Postgres, Loki, Tempo, Prometheus, Grafana and Alloy's debug UI (12345) on
  localhost; Alloy's other ports and Tempo's 4318 not published. Alloy's debug UI stays local on
  purpose (unauthenticated, and Alloy runs as root with the Docker socket); on the Pi it is reached
  through an SSH tunnel, described in the README.
- On the Pi, Prometheus (host network) scrapes the app at `<tailscale-address>:8081`: add that job to
  the Pi's own `prometheus.yml` (never to this repo), after backing the file up.

## The Pi's existing monitoring (checked 2026-12-17)

- Grafana 13.2.1 and Prometheus run from `~/homelab/monitoring/docker-compose.yml`, with host
  networking and `restart: unless-stopped`.
- Both keep their data in named volumes, so recreating a container keeps dashboards and metrics.
- `prometheus.yml` is a file next to that Compose file. Grafana has no provisioning mounts yet.

## Plan for reusing it

- Back up `prometheus.yml` and the Compose file before editing them.
- Recreate Grafana without pulling, so its version doesn't change.
- Use Pi-specific data source settings: `localhost` URLs instead of container names. Add a
  Prometheus data source with uid `prometheus` (the dashboard expects it), under a new name and
  not as the default, so the existing dashboards are untouched. Add Loki and Tempo.

## To check before deploying

- The existing dashboards and scrape jobs still work after the changes.
- After a reboot, the app can still bind to the Tailscale address. If Docker starts before
  Tailscale has its address the bind fails; the fix would be a systemd drop-in making Docker start
  after `tailscaled` (edits the Pi's Docker unit, so ask first). The Pi is to be rebooted for this.
- On the Pi, `ss -tlnp` shows 8081 on the Tailscale address only and 5432, 3100, 3200 and 12345 on
  127.0.0.1. From another tailnet device `http://<tailscale-address>:8081/readyz` answers; from a LAN
  device the Pi's LAN address refuses 8081 and 5432.
- The Pi's Docker version: older Docker could expose ports bound to 127.0.0.1 to other hosts on the
  same LAN segment (believed fixed in Engine 28; not verified). The LAN check above covers it.

## Security

| ID | Severity | Item | Status |
|---|---|---|---|
| SEC1 | High | Publish ports only on the addresses listed under Setup decisions. Checked on a PC with its real Tailscale address; the Pi checks are under "To check before deploying" | Done |
| SEC2 | High | No login on the API; access is limited by the network instead | Accepted risk |
| SEC3 | High | Replace default passwords: you type them into `.env`, there is no default, and Compose refuses to start without them (Grafana's is passed through in Compose) | Done |
| SEC4 | High | Alloy runs as root with the Docker socket; revisit with Kubernetes | Accepted risk |
| SEC5 | Medium | Accept only JSON request bodies (415 otherwise) | Done |
| SEC6 | Medium | Run the app container as non-root (user 10001) | Done |
| SEC7 | Low | Add basic security headers | Done |
| SEC8 | Low | Don't trust incoming trace headers | Done |

## Reliability and data safety

| ID | Item | Status |
|---|---|---|
| REL1 | Add `restart: unless-stopped` to every service. Checked on a PC: Docker engine restart and a crashed process both bring services back. Still to check: a Pi reboot | Done |
| REL2 | Database backups, planned and built last, but in place before real data goes on the Pi. Proposed: nightly `pg_dump` to the SSD, 14 days kept, copied to the PC now and then, restore tested | Agreed (last) |
| REL3 | Memory limits: app 64 MiB (plus `GOMEMLIMIT`), Postgres 256, Loki 192, Tempo 256, Alloy 128; adjust after a week on the Pi. Checked on the Pi: Docker enforces limits (cgroup v2; `-m 64m` gave `memory.max` 67108864). Under a light test load on a PC the containers used 11 MiB (app), 43 (Postgres), 77 (Loki), 94 (Tempo) and 74 (Alloy) of their limits, and none was killed. Open for later: Loki, Tempo and Alloy are Go programs with no `GOMEMLIMIT` (only the app has one), and Go does not read the container's limit, so they could be killed at their cap instead of collecting garbage harder; decide values (about 75-80% of each cap) from real Pi data | Done |
| REL4 | Escape the database connection string, with a test | Done |
| REL5 | The deployed Postgres also gets an empty `jobtrace_test` database from `docker/init-test-db.sql`. Left as it is: it is empty, only reachable on localhost, and tests run against it instead of the real data. Revisit if the Pi gets its own Compose file | Accepted risk |
| REL6 | Let an older release start on a database a newer one has migrated, so a release can be undone. Relies on each migration keeping the previous release working | Done |
