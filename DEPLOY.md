# Deploying JobTrace

How to run JobTrace on the Raspberry Pi. Commands run in the repository folder on the Pi,
`~/jobtrace`, unless a step says otherwise.

## Before you start

Run these on the Pi. They change nothing; keep the output.

```
docker ps -a
docker info --format '{{.ServerVersion}} {{.DockerRootDir}}'
free -m
df -h /
swapon --show
tailscale ip -4
systemctl is-active cron
sudo ufw status
ss -tln
```

- `docker ps` works without `sudo`, which the scripts need.
- None of the containers updates others by itself, as Watchtower would.
- `free` shows about 2900 available, and `cron` says `active`.
- Log in to Grafana and make sure its password is not still `admin`. It will show JobTrace's logs.
- Do not switch `ufw` on without allowing SSH first, or you can lock yourself out.

Then run `sudo reboot` and check that recall-dsa, Grafana, Prometheus and node exporter all come
back. If something fails to come back later, you will know it was working before.

## First-time setup

The Pi needs Docker with Compose, git and Tailscale.

1. **Make the image public**, once, so the Pi can download it without a password. On GitHub: your
   profile, Packages, `jobtrace`, Package settings, Change visibility, Public. **A public package
   cannot be made private again.** It holds the program, the migrations and the web files, never
   `.env` or your data.
2. Check JobTrace's ports are free. This should print nothing:

   ```
   ss -tln | grep -E ':(8081|5432|3100|3200|12345) '
   ```

3. Download the repository:

   ```
   git clone https://github.com/ZadeNova/jobtrace.git ~/jobtrace
   cd ~/jobtrace
   ```

4. Create the settings file, readable by you only, and edit it:

   ```
   cp .env.example .env
   chmod 600 .env
   nano .env
   ```

   | Setting | Value |
   |---|---|
   | `POSTGRES_PASSWORD` | A long random one, such as the output of `openssl rand -hex 24` |
   | `APP_BIND_ADDRESS` | The Pi's Tailscale address, from `tailscale ip -4` |
   | `COMPOSE_FILE` | Remove the `#` in front, so this repository's Prometheus and Grafana are left out |
   | `DISCORD_WEBHOOK_URL` | See [Backups](#backups) |
   | `GRAFANA_ADMIN_PASSWORD` | Leave empty |

5. Let Docker use the Tailscale address before it exists. After a reboot Docker can start before
   Tailscale has given the Pi its address; the app then fails to start, and Docker does not try
   again. This Linux setting prevents that:

   ```
   echo 'net.ipv4.ip_nonlocal_bind=1' | sudo tee /etc/sysctl.d/99-jobtrace.conf
   sudo sysctl --system
   ```

   It applies to the whole Pi. One side effect: a mistyped `APP_BIND_ADDRESS` no longer gives an
   error, the app just cannot be reached. To undo it, delete that file and run
   `sudo sysctl net.ipv4.ip_nonlocal_bind=0`.
6. Deploy: `scripts/deploy.sh`
7. Check it:
   - `curl http://<tailscale-address>:8081/readyz` answers `ok`.
   - `ss -tln` shows 8081 on the Tailscale address only, and 5432, 3100, 3200 and 12345 on
     `127.0.0.1`.
   - `curl http://127.0.0.1:12345/-/ready` answers `Alloy is ready.` Alloy has no health check, so
     the deploy script reports it healthy even when it never finished starting.
   - Another device on your tailnet can open `http://<tailscale-address>:8081`, and a device that is
     only on your home network cannot.
8. Run `sudo reboot`, and check that `/readyz` still answers and the other services came back.
9. [Connect Prometheus and Grafana](#connecting-prometheus-and-grafana).
10. [Set up backups](#backups).
11. [Set up alerts](#alerts).

## Connecting Prometheus and Grafana

These steps change the monitoring stack that already runs on the Pi, so they run in its folder.

1. Keep a copy of both files:

   ```
   cd ~/homelab/monitoring
   cp docker-compose.yml docker-compose.yml.bak
   cp prometheus.yml prometheus.yml.bak
   ```

2. Back up Grafana's own data: your dashboards, users and settings. Grafana is down while this
   runs, and the packing command prints nothing until it finishes, so wait for the prompt. The file
   holds password hashes, so it is made readable by you only.

   ```
   docker compose stop grafana
   (umask 077 && docker run --rm --volumes-from grafana --entrypoint tar grafana/grafana:latest -C /var/lib/grafana -czf - . > grafana-data.tar.gz)
   docker compose start grafana
   tar -tzf grafana-data.tar.gz | grep grafana.db
   ```

   The last command must print `./grafana.db`.
3. In Grafana, open Connections, Data sources. No data source may already be called `JobTrace ...`,
   and none may have the uid `prometheus`, `loki` or `tempo` (the uid is the last part of its page
   address). If one does, stop here: Grafana would not start.
4. Under `scrape_configs:` in `prometheus.yml`, add the following. The job name must be `jobtrace`,
   because the dashboard filters on it.

   ```yaml
     - job_name: 'jobtrace'
       static_configs:
         - targets: ['<tailscale-address>:8081']
     # Whether logs are being collected. Only the few series the dashboard uses are kept.
     - job_name: 'alloy'
       static_configs:
         - targets: ['localhost:12345']
       metric_relabel_configs:
         - source_labels: [__name__]
           regex: 'loki_write_sent_entries_total|loki_write_dropped_entries_total|process_resident_memory_bytes'
           action: keep
   ```

   If you connected JobTrace before the `alloy` job was added here, add just that job, then do
   step 5, and run `docker compose restart grafana` so that "Open trace" works on the new log lines.

5. Check the file, and only if it passes, restart Prometheus:

   ```
   docker run --rm --entrypoint promtool -v "$PWD/prometheus.yml:/check.yml:ro" prom/prometheus:latest check config /check.yml
   docker compose restart prometheus
   ```

6. In `docker-compose.yml`, add three lines to the `volumes:` of the `grafana` service:

   ```yaml
         - ../../jobtrace/observability/grafana/pi/datasources.yml:/etc/grafana/provisioning/datasources/jobtrace.yml:ro
         - ../../jobtrace/observability/grafana/provisioning/dashboards/dashboards.yml:/etc/grafana/provisioning/dashboards/jobtrace.yml:ro
         - ../../jobtrace/observability/grafana/dashboards:/etc/grafana/dashboards:ro
   ```

   **From now on, do not move or delete `~/jobtrace`.** Grafana reads these from it, and without
   them it may not start at all, taking your other dashboards with it. To remove JobTrace, take
   these lines out first and recreate Grafana.
7. Recreating Grafana uses whatever `grafana/grafana:latest` is on the Pi now. These two commands
   should print the same ID.

   ```
   docker inspect --format '{{.Image}}' grafana
   docker image inspect --format '{{.Id}}' grafana/grafana:latest
   ```

   If they differ, a newer Grafana has been downloaded, and the next step would upgrade it. First
   give the running one a name of its own, then change `image:` under `grafana` in
   `docker-compose.yml` to `grafana/grafana:current`:

   ```
   docker tag "$(docker inspect --format '{{.Image}}' grafana)" grafana/grafana:current
   ```

8. Recreate Grafana only, without downloading anything. Its dashboards and users are kept.

   ```
   docker compose up -d --no-deps --pull never grafana
   ```

9. Check: your own dashboards still work, the three `JobTrace` data sources pass "Save & test", and
   the JobTrace dashboard shows data after you have used the app, with "Log collector" reading Up. In Explore, `JobTrace Loki` returns
   lines for `{container="jobtrace-app"}`, and "Open trace" on one of them shows its trace. If the
   dashboard is not listed, open `http://<tailscale-address>:3000/d/adzvf4w`. Then `sudo reboot` and
   check once more.

To undo: copy the two `.bak` files back (if you changed `image:` in step 7, change it again), then
run `docker compose up -d --no-deps --pull never grafana` and `docker compose restart prometheus`.
The dashboard goes, but the three `JobTrace` data sources stay in Grafana, unused. They do no harm, and
doing these steps again works with them there.

Only if Grafana's own dashboards or users are damaged, put its data back as it was in step 2.
Anything changed in Grafana since then is lost:

```
docker compose stop grafana
docker run --rm -i --user 0 --volumes-from grafana --entrypoint tar grafana/grafana:latest -C /var/lib/grafana -xzf - < grafana-data.tar.gz
docker compose start grafana
```

## Alerts

The Pi's Grafana sends a Discord message when the app stops answering, or cannot reach its database,
for about 2 minutes, and another when it is over. While a problem lasts, the message repeats every 7
days. The rules are in `observability/grafana/provisioning/alerting/alerts.yml`.

Set up once, after [connecting Grafana](#connecting-prometheus-and-grafana) and after deploying a
release that has that file:

1. Keep a copy of the monitoring file:

   ```
   cd ~/homelab/monitoring
   cp docker-compose.yml docker-compose.yml.before-alerts
   ```

2. Give Grafana the webhook. This copies it from JobTrace's `.env` without showing it:

   ```
   (echo; grep '^DISCORD_WEBHOOK_URL=' ~/jobtrace/.env | sed 's/^/JOBTRACE_/') >> .env
   chmod 600 .env
   grep -c '^JOBTRACE_DISCORD_WEBHOOK_URL=https' .env
   ```

   The last command must print `1`. If this folder is in git, keep `.env` out of it.

3. In `docker-compose.yml`, add one line to the `volumes:` of the `grafana` service:

   ```yaml
         - ../../jobtrace/observability/grafana/provisioning/alerting/alerts.yml:/etc/grafana/provisioning/alerting/jobtrace.yml:ro
   ```

   and one to its `environment:` (add that key if there is none). If the lines already there start
   with `-`, write it as `- JOBTRACE_DISCORD_WEBHOOK_URL=${JOBTRACE_DISCORD_WEBHOOK_URL:?}`:

   ```yaml
         JOBTRACE_DISCORD_WEBHOOK_URL: ${JOBTRACE_DISCORD_WEBHOOK_URL:?}
   ```

4. `docker compose config --quiet` prints nothing if the file is valid.
5. Do the image check in [step 7](#connecting-prometheus-and-grafana) again, then recreate Grafana:
   `docker compose up -d --no-deps --pull never grafana`
6. In Grafana, open Alerting, Alert rules: the `JobTrace` folder holds two rules. Then test them:
   `docker stop jobtrace-app`, wait for the message (about 4 minutes), `docker start jobtrace-app`,
   and wait for the second one.

From now on, do not go back to a commit from before the alert file was added: Grafana would find
nothing to mount and might not start. After a release that changes the file, run
`docker compose restart grafana` here. To mute an alert for a while, use Alerting, Silences.

To remove the alerts, taking the lines out is not enough, because Grafana keeps what it loaded. Save
this as `~/homelab/monitoring/remove-jobtrace-alerts.yml`:

```yaml
apiVersion: 1
deleteRules:
  - orgId: 1
    uid: jobtrace-app-down
  - orgId: 1
    uid: jobtrace-database-down
deleteContactPoints:
  - orgId: 1
    uid: jobtrace-discord
```

Replace the volume line with `./remove-jobtrace-alerts.yml:/etc/grafana/provisioning/alerting/jobtrace.yml:ro`
and recreate Grafana. Then take out both added lines, recreate it once more, and delete the file.

## Releasing

Push to `main`, wait for CI to go green, then on the Pi:

```
scripts/deploy.sh
```

It downloads the newest commit's image, backs up the database, checks out that commit, starts it and
waits until it is healthy. If there is no image yet, or the backup fails, nothing changes. Restarting
takes the app down for a few seconds.

Then check that logs are still collected, since Alloy has no health check:
`curl http://127.0.0.1:12345/-/ready` answers `Alloy is ready.`

The Pi's checkout is left on the deployed commit, so do not `git pull` or edit files there: the script
refuses to run over edited files. After changing `.env`, run it again. Containers whose settings did
not change are left running, so to restart a stuck app use `docker compose restart app`. If it is
unreachable after a reboot, see [that section](#if-the-app-is-unreachable-after-a-reboot) instead.

A release that changes the JobTrace dashboard shows up in Grafana within a minute. One that changes
`observability/grafana/pi/datasources.yml` or `observability/grafana/provisioning/alerting/alerts.yml`
needs `docker compose restart grafana` in `~/homelab/monitoring`.

## If the app is unreachable after a reboot

If the app could not get its address while the Pi was starting, `docker compose restart app` and
`docker compose up -d` leave it with no network, restarting over and over. Create it again:

```
docker compose up -d --force-recreate app
```

Then check step 5 of the first-time setup was done.

## Going back

If a release does not become healthy, the script shows the app's log and the command to go back. **The
app stays down until you run it.** To go back at any other time:

```
scripts/deploy.sh <commit>
```

- What has been deployed is listed in `~/jobtrace-backups/deployments.log`.
- Going back also brings back that commit's memory limits. Commits before `92dfeba` give Alloy too
  little to start on the Pi, while the script still says `running`. After going back to one, run
  `docker update --memory 384m --memory-swap 768m jobtrace-alloy` and
  `docker compose restart alloy`, then check it as under [Releasing](#releasing).
- Only the last commit of each push has an image.
- Only the code goes back. Your data stays as it is, and going back more than one release may not work,
  because a migration only has to keep the release before it working.
- If a migration failed, going back is not enough by itself: see
  [If a migration failed](#if-a-migration-failed).

## If a migration failed

A migration that fails leaves the database marked "dirty". The app then refuses to start, including
older releases, and `docker compose logs app` shows `Dirty database version N`.

1. Stop the app: `docker compose stop app`
2. See what went wrong, and which migration it was. Only the first attempt logs the cause, so look
   before going back: starting another release throws this log away.

   ```
   docker compose logs app | grep -m1 'migration failed'
   docker compose exec -T postgres sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c "SELECT version, dirty FROM schema_migrations;"'
   ```

3. Check that none of it was applied. The file is `migrations/00000N_....up.sql`, and `\d <table>`
   in `psql` shows a table's columns and constraints. A file's statements run together as one
   transaction, so normally nothing is left behind. The exceptions are a file with its own `COMMIT`,
   and a statement that cannot run in a transaction, such as `CREATE INDEX CONCURRENTLY`.
4. If nothing was applied, mark the database as being at the version before, then go back to the
   release that worked (the failed deploy printed the command):

   ```
   docker compose exec -T postgres sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c "UPDATE schema_migrations SET version = <N-1>, dirty = false;"'
   scripts/deploy.sh <commit>
   ```

   If something was applied, or you are not sure, do not edit the version. Follow
   [Restoring a backup](#restoring-a-backup) with the backup the failed deploy took before starting
   the release: its `backup: wrote ...` line names the file. Without that output, take the newest one
   dated before that release's first `failed` line in `~/jobtrace-backups/deployments.log`.

Then fix the cause before releasing again. If the SQL itself is wrong, correct that file: it has
never run successfully anywhere. If it worked on your PC and failed on the Pi, the data on the Pi is
the cause; change the data, then deploy the same commit again. A later migration cannot help, because
this one runs first.

## Backups

`scripts/backup.sh` writes the database to `~/jobtrace-backups` and deletes backups 8 days old or
more, but only after the new one has been written and read back. Run every 3 days, that keeps 3
scheduled backups, plus the ones taken by recent deploys. If it fails, it sends a message to Discord.

Setup:

1. In a private Discord channel: Edit channel, Integrations, Webhooks, New webhook, Copy webhook URL.
2. Put it in `.env` as `DISCORD_WEBHOOK_URL=...`. Anyone with the address can post to the channel, so
   treat it like a password.
3. Run `scripts/backup.sh` once by hand. This also creates the backup folder.
4. Schedule it with `crontab -e`, replacing `<user>` and the folder:

   ```
   15 3 */3 * * /home/<user>/jobtrace/scripts/backup.sh >> /home/<user>/jobtrace-backups/backup.log 2>&1
   ```

   That is 03:15 on the 1st, 4th, 7th and so on of each month, sometimes closer together where one
   month meets the next. A run missed because the Pi was off is not made up.

The backups are on the same disk as the database, so a failed drive loses both. To keep a copy on
your PC as well (optional), run this in PowerShell from the repository on the PC:

```
powershell -ExecutionPolicy Bypass -File scripts\pull-backup.ps1 <user>@<pi>
```

It copies the newest backup into `jobtrace-backups` in your user folder and keeps the newest 3 there.
Windows blocks scripts by default; `-ExecutionPolicy Bypass` allows this one run.

A message is only sent if the script runs. It cannot tell you that the Pi was off or that cron did not
start it.

## Restoring a backup

This **replaces everything in the database** with what the backup holds.

1. Back up the current state first, so this can be undone: `scripts/backup.sh`. That also deletes
   backups that have reached 8 days, so if you want one of the oldest, copy it elsewhere before this.
2. Stop the app: `docker compose stop app`
3. Replace the database with an empty one:

   ```
   docker compose exec -T postgres sh -c 'dropdb --force -U "$POSTGRES_USER" "$POSTGRES_DB" && createdb -U "$POSTGRES_USER" "$POSTGRES_DB"'
   ```

4. Load the backup, naming the file you want:

   ```
   docker compose exec -T postgres sh -c 'pg_restore --single-transaction -U "$POSTGRES_USER" -d "$POSTGRES_DB"' < ~/jobtrace-backups/jobtrace-<date>.dump
   ```

5. Start the app, which brings an older backup up to the current schema: `docker compose start app`.
   After a failed migration, run `scripts/deploy.sh <commit>` with the release that worked instead,
   or the failed migration would run again.
6. Check your applications are there.

## Alloy's debug UI

Alloy is the agent that reads the containers' logs and sends them to Loki. Its page shows the
pipeline as a graph: the containers it found, whether each stage is healthy, and whether pushing to
Loki is failing. Open it when logs stop appearing in Grafana; `docker logs jobtrace-alloy` is the
quick alternative.

It is published on `127.0.0.1:12345` only, so other machines cannot reach it, Tailscale included. On
the machine running the stack, open http://localhost:12345. For the Pi, open a tunnel from your PC
and browse to the same address on the PC:

```
ssh -L 12345:localhost:12345 <user>@<pi>
```

Then use "Graph" to see the components. Close the tunnel with Ctrl+C. If port 12345 is busy on your
PC, use another one, for example `-L 22345:localhost:12345`.

## Changing a password later

Postgres reads its password only when it first creates its data volume, and Grafana only the first
time it starts, so editing `.env` afterwards changes nothing by itself. Change it inside the service
first, then update `.env` and recreate the containers. The Grafana line is for the stack on a PC; the
Pi's Grafana is not JobTrace's.

```
docker compose exec postgres psql -U jobtrace -d jobtrace -c "ALTER USER jobtrace PASSWORD 'new-password'"
docker compose exec grafana grafana cli admin reset-admin-password 'new-password'
# edit .env, then:
docker compose up -d
```

A single quote in the Postgres password has to be doubled inside the SQL string.

## Disk use

What keeps the SSD from filling up:

| Data | Limit | Set in |
|---|---|---|
| Logs (Loki) | 7 days, then deleted within a few hours | `observability/loki-config.yaml` |
| Traces (Tempo) | 7 days | `observability/tempo.yaml` |
| Metrics | 15 days, Prometheus's default | The Pi's own Prometheus, not this repository |
| Docker's log of each JobTrace container | 2 files of 5 MB | `docker-compose.yml` |
| Backups | 8 days old or more are deleted when a backup runs | `scripts/backup.sh` |
| Copies on the PC | The newest 3 | `scripts/pull-backup.ps1` |

Not cleaned up: each release leaves its app image on the Pi, about 35 MB. The database grows only
with what you enter.

To check (these change nothing):

```
df -h /
docker system df
docker inspect prometheus --format '{{.Args}}'
docker ps -aq | xargs docker inspect --format '{{.Name}} {{.HostConfig.LogConfig.Config}}'
```

The third shows Prometheus's settings: with no `retention` flag it keeps 15 days. The fourth shows
each container's log limit, including the ones that are not JobTrace's: an empty `map[]` means that
log can grow without end.
