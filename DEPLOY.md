# Deploying JobTrace

How to run JobTrace on the Raspberry Pi. Commands run in the repository folder on the Pi,
`~/jobtrace`, unless a step says otherwise.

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

5. Deploy: `scripts/deploy.sh`
6. Check it:
   - `curl http://<tailscale-address>:8081/readyz` answers `ok`.
   - `ss -tln` shows 8081 on the Tailscale address only, and 5432, 3100, 3200 and 12345 on
     `127.0.0.1`.
   - Another device on your tailnet can open `http://<tailscale-address>:8081`, and a device that is
     only on your home network cannot.
7. [Connect Prometheus and Grafana](#connecting-prometheus-and-grafana).
8. [Set up backups](#backups).

## Connecting Prometheus and Grafana

These steps change the monitoring stack that already runs on the Pi, so they run in its folder.

1. Keep a copy of both files:

   ```
   cd ~/homelab/monitoring
   cp docker-compose.yml docker-compose.yml.bak
   cp prometheus.yml prometheus.yml.bak
   ```

2. In Grafana, open Connections, Data sources. No data source may already be called `JobTrace ...`,
   and none may have the uid `prometheus`, `loki` or `tempo` (the uid is the last part of its page
   address). If one does, stop here: Grafana would not start.
3. Under `scrape_configs:` in `prometheus.yml`, add the following. The job name must be `jobtrace`,
   because the dashboard filters on it.

   ```yaml
     - job_name: 'jobtrace'
       static_configs:
         - targets: ['<tailscale-address>:8081']
   ```

4. Check the file, and only if it passes, restart Prometheus:

   ```
   docker run --rm --entrypoint promtool -v "$PWD/prometheus.yml:/check.yml:ro" prom/prometheus:latest check config /check.yml
   docker compose restart prometheus
   ```

5. In `docker-compose.yml`, add three lines to the `volumes:` of the `grafana` service:

   ```yaml
         - ../../jobtrace/observability/grafana/pi/datasources.yml:/etc/grafana/provisioning/datasources/jobtrace.yml:ro
         - ../../jobtrace/observability/grafana/provisioning/dashboards/dashboards.yml:/etc/grafana/provisioning/dashboards/jobtrace.yml:ro
         - ../../jobtrace/observability/grafana/dashboards:/etc/grafana/dashboards:ro
   ```

6. Recreating Grafana uses whatever `grafana/grafana:latest` is on the Pi now. These two commands
   should print the same ID. If they do not, a newer Grafana has been downloaded and the next
   command would upgrade it.

   ```
   docker inspect --format '{{.Image}}' grafana
   docker image inspect --format '{{.Id}}' grafana/grafana:latest
   ```

7. Recreate Grafana only, without downloading anything. Its dashboards and users are kept.

   ```
   docker compose up -d --no-deps --pull never grafana
   ```

8. Check: your own dashboards still work, the three `JobTrace` data sources pass "Save & test", and
   the JobTrace dashboard shows data after you have used the app.

To undo: copy the two `.bak` files back, then run
`docker compose up -d --no-deps --pull never grafana` and `docker compose restart prometheus`. The
dashboard goes, but the three `JobTrace` data sources stay in Grafana, unused. They do no harm, and
doing these steps again works with them there.

## Releasing

Push to `main`, wait for CI to go green, then on the Pi:

```
scripts/deploy.sh
```

It downloads the newest commit's image, backs up the database, checks out that commit, starts it and
waits until it is healthy. If there is no image yet, or the backup fails, nothing changes. Restarting
takes the app down for a few seconds.

The Pi's checkout is left on the deployed commit, so do not `git pull` or edit files there: the script
refuses to run over edited files. After changing `.env`, run it again. Containers whose settings did
not change are left running, so to restart a stuck app use `docker compose restart app`.

A release that changes the JobTrace dashboard shows up in Grafana within a minute. One that changes
`observability/grafana/pi/datasources.yml` needs `docker compose restart grafana` in
`~/homelab/monitoring`.

## Going back

If a release does not become healthy, the script shows the app's log and the command to go back. **The
app stays down until you run it.** To go back at any other time:

```
scripts/deploy.sh <commit>
```

- What has been deployed is listed in `~/jobtrace-backups/deployments.log`.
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

`scripts/backup.sh` writes the database to `~/jobtrace-backups` and deletes backups older than 14
days, but only after the new one has been written and read back. If it fails, it sends a message to
Discord.

Setup:

1. In a private Discord channel: Edit channel, Integrations, Webhooks, New webhook, Copy webhook URL.
2. Put it in `.env` as `DISCORD_WEBHOOK_URL=...`. Anyone with the address can post to the channel, so
   treat it like a password.
3. Run `scripts/backup.sh` once by hand. This also creates the backup folder.
4. Schedule it with `crontab -e`, replacing `<user>` and the folder:

   ```
   15 3 * * * /home/<user>/jobtrace/scripts/backup.sh >> /home/<user>/jobtrace-backups/backup.log 2>&1
   ```

The backups are on the same disk as the database, so copy them to your PC every week:

```
scp "<user>@<pi>:jobtrace-backups/*.dump" <folder-on-the-pc>
```

A message is only sent if the script runs. It cannot tell you that the Pi was off or that cron did not
start it.

## Restoring a backup

This **replaces everything in the database** with what the backup holds.

1. Back up the current state first, so this can be undone: `scripts/backup.sh`. That also deletes
   backups that have reached 14 days, so if you want one of the oldest, copy it elsewhere before this.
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
