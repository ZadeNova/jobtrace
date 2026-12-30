# Plan

What is left to do, in order. Finished work is in the git history, and the reasons behind it are in
[DESIGN_DECISIONS.md](DESIGN_DECISIONS.md). Older notes there cite item IDs such as `API3` or `QA4`;
the lists they came from are in the git history too.

Approved on 2026-12-23. Target: phases 1 and 2 done and phase 3 started by 2026-12-31, the rest in
January.

## Phases

### 1. Prepare the deployment (repo)

- **Done.** Move Prometheus and Grafana into `docker-compose.override.yml`. A PC loads it by itself; the Pi
  sets `COMPOSE_FILE=docker-compose.yml` to skip it.
- **Done.** Give the app a healthcheck on `/readyz` and an image name that takes a version.
- **Done.** Dashboard: leave `/metrics`, `/healthz` and `/readyz` out of the panels, and filter on
  `job="jobtrace"`.
- **Done.** CI: build on a GitHub ARM runner, start the image to check it, and publish it from `main` to GHCR,
  tagged with the commit ID, after the tests pass.
- **Done.** `backup.sh`: write to a temporary name, rename on success, only then delete old backups. Send a
  message if it fails.
- **Done.** `deploy.sh`: download, back up, start, wait until healthy. Save the version in `.env`. No automatic
  rollback.
- **Done.** Grafana provisioning files for the Pi's existing Grafana.
- **Done.** Guide (`DEPLOY.md`): setup, releasing, going back, restoring and recovering from a failed
  migration.

**Done on 2026-12-23:** a tested image is published, both scripts work, and a backup restore and a
failed migration recovery were rehearsed on a stand-in Pi.

### 2. Deploy to the Pi

- Before changing anything: the read-only checks in `DEPLOY.md`, then a reboot to see that everything
  on the Pi comes back today. Reboot again after the app is deployed and after Grafana is connected.
- Make the published image public (once, by hand) and create `.env`.
- Back up the monitoring files, deploy with an empty database, then connect Prometheus and Grafana,
  following `DEPLOY.md`.
- Schedule a backup every 3 days. **Done** (2026-12-24): the job is in cron and a restore was tested on
  the Pi. The first scheduled run is still to be seen. A copy on the PC is optional
  (`scripts/pull-backup.ps1`).
- Observability changes after using it (2026-12-24): quieter logs with a `route` filter, an error
  counter, a rebuilt dashboard and a scrape of Alloy. The Alloy job is added to the Pi's
  `prometheus.yml` by hand. **Done:** released as `e0f5038`; every tile read healthy on the Pi.
- Alerts to Discord: app down, or database down, for about 2 minutes, so a release does not set them
  off. **Done** (2026-12-24): released as `fa9f145`, and stopping the app on the Pi sent both messages.
  Never go back past that commit: Grafana mounts its alert file.
- README rewritten with screenshots. **Done** (2026-12-25).
- Going back to an earlier release was not tried on the Pi, by choice (2026-12-24); it was rehearsed on
  the PC and the stand-in Pi.
- Delete the test applications before entering real data. **Done** (2026-12-24): real data is in.
- Added after using the deployed app (2026-12-24): the status order is enforced, `assessment` and
  `accepted` are statuses (migration `000008`), and the flow chart was redrawn. Releasing it serves as the second
  release.

**Done when:** it survives a reboot, a scheduled backup ran, a restore worked, and stopping the app sends
an alert and a recovery message. Only then enter real data.

### 3. Kubernetes on the PC (k3d, test data only)

**Basic setup done** (2026-12-30), in `k8s/`: everything in the first two points, and a rolling update
and rollback under load with no failed requests. **Left:** the backup CronJob and restore, and CI.

- Namespace, ConfigMap, Secret, Deployment and Service; Postgres as a StatefulSet with a volume.
- Probes, resource limits, non-root. Break things and debug them with `kubectl`.
- Rolling update and rollback under load, measuring failed requests.
- Backup CronJob and a restore.
- CI starts a temporary k3d cluster, applies the files and waits for the app to be healthy.
- Out of scope: Helm, Ingress, GitOps. No Secret values in the repo.
- The published image is ARM only: build locally and import it into k3d.

**Done when:** a fresh cluster starts from the repo with documented commands, a rolling update fails no
requests, a bad release has been undone and a backup restored.

### 4. Kubernetes on the Pi

- Install k3s empty and wait an hour. Stop if less than about 1.4 GiB of memory is available.
- Back up, stop the Compose copy, move the app and database. Then Loki, Tempo and Alloy (Alloy reads
  logs through the Kubernetes API, without root or the Docker socket). Grafana and Prometheus stay on
  Docker.
- Reconnect: the Kubernetes backup stores its files outside k3s volumes, Prometheus gets the new
  address, and logs keep the label `container="jobtrace-app"`.
- Keep only the intended ports reachable, including k3s's own 6443 and 10250.
- **Going back to Compose:** keep the old volume until this phase is accepted. Back up the k3s
  database first, restore it into Compose, check it, and only then uninstall k3s. Uninstalling deletes
  its data.

**Done when:** after a day, at least 500 MiB is available, nothing was killed for memory, it survives
a reboot, and backups, alerts, logs and traces work. Check memory again after a week.

### 5. Cleanup and README

Shorten the decision notes and put the main ones at the top. Small code tidy-ups. Design the README
together.

### 6. Automatic deployment (optional, last)

A push that passes the tests deploys itself. GitHub joins the tailnet with workload identity
federation, may reach only the Pi's SSH port, and uses a key that can run only the deploy step.

## The Pi

- 4 GB RAM (about 2.9 GiB available), 512 GB SSD, Ubuntu, aarch64. Docker 29.8.0, Compose 5.5.1.
  Accessed over Tailscale.
- Grafana 13.2.1, Prometheus and node exporter run from `~/homelab/monitoring/docker-compose.yml`:
  `latest` images, host networking, named volumes, no Grafana provisioning mounts, one scrape job.
  Recreate Grafana without pulling, so its version does not change.
- `ufw` is active: it denies incoming connections except on the Tailscale interface. Ports that
  Docker publishes bypass it.
- `net.ipv4.ip_nonlocal_bind=1` was already set in `/etc/sysctl.d/99-nonlocal-bind.conf`, besides
  JobTrace's own file.
- Ports taken: 22, 3000, 8080 (recall-dsa), 9090, 9100. JobTrace uses 8081 at the Tailscale address,
  and 5432, 3100, 3200 and 12345 on 127.0.0.1.
- Its new data sources are named `JobTrace ...` and none is the default, so existing dashboards are
  untouched.
- Add the scrape job to the Pi's own `prometheus.yml` (never to this repo), after backing it up.

**Check when deploying**

- The existing dashboards and scrape jobs still work.
- After a reboot the app still answers at the Tailscale address. `DEPLOY.md` sets
  `net.ipv4.ip_nonlocal_bind=1` for the case where Docker starts before Tailscale.
- `ss -tlnp` shows 8081 on the Tailscale address only, and 5432, 3100, 3200 and 12345 on 127.0.0.1.
  Another tailnet device gets an answer from `/readyz`; a LAN device is refused.

## Open items

| Item | When |
|---|---|
| Tempo and Alloy have no `GOMEMLIMIT`, so they could be killed at their memory limit. Set about 75 to 80% of each limit from real Pi data. Readings on 2026-12-24: Tempo 230 of 384 MiB, Alloy 49 of 384 just after a restart. Also check Loki's new 256 MiB limit and `GOMEMLIMIT=200MiB` (it held 156 of 192) | After a week on the Pi |
| Deletion of old logs and traces has not been seen on the Pi (Loki's was tested on a throwaway copy, Tempo's never). Check that neither shows much older than 7 days (see `DEPLOY.md`, Disk use) | From 2027-01-03 |
| Plotly 2.35.0 is a major version behind; Alpine and the Docker images were not checked for updates | Not planned |
| Synthetic load generator, against a separate database, never the real one. Set `OTEL_TRACES_SAMPLER=parentbased_traceidratio` and `OTEL_TRACES_SAMPLER_ARG=0.1` for a load run | Optional |

## Accepted risks and decisions not to change

- **No login on the API.** Access is limited by the network.
- **The README's screenshots show real applications** (the totals, and the Google one with its interview
  dates), by choice (2026-12-25).
- **Backups are on the same SSD as the database**, with no regular copy elsewhere (2026-12-24). If the
  drive fails, both are lost.
- **A device on the home network could reach the app** by routing to the Tailscale address through
  the Pi. It takes someone who is already on that network and knows the address.
- **Alloy runs as root with the Docker socket.** Resolved if it moves to Kubernetes.
- **The deployed Postgres also has an empty `jobtrace_test` database.** It is only reachable on
  localhost.
- `PATCH` cannot set `notes` back to null; sending `""` clears it.
- Dates are sent as `2026-12-01` and returned as `2026-12-01T00:00:00Z`.
- No frontend tests, since the project has no Node.
