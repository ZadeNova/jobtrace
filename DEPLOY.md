# Deploying JobTrace

How to run JobTrace on the Raspberry Pi. First-time setup and recovering from a failed migration are
still to be written. Commands run in the repository folder on the Pi.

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
- If a migration failed halfway, going back does not help either; see the recovery steps (to be
  written).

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

5. Start the app, which brings an older backup up to the current schema: `docker compose start app`
6. Check your applications are there.
