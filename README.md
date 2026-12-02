# Marlin Stash
Persist logs directly to a postgres instance

## Build and install
Build and install using
```
sudo su
sh mk.sh 0.0.1
```
This installs the binary to `/usr/local/bin/marlinstash` and, if there is no config yet, copies `example_config.yml` to `/etc/marlinstash/config.yml`. An existing config is not overwritten.

## Configure
marlinstash reads `/etc/marlinstash/config.yml` by default, or the file given with `--config`. See `example_config.yml`:

- `database_*`: the Postgres database to write to. marlinstash creates its tables when it starts.
- `host`: name of this machine, stored with every record.
- `log_timezone`: optional, timezone of the time in the log files. See [Time in log lines](#time-in-log-lines).
- `retention_days`: optional, delete rows older than this many days. Off by default, see [Retention](#retention).
- `store_entry_lines`: optional, store every log line as it is in `entry_lines`. Off by default, see [Raw lines and archive copies](#raw-lines-and-archive-copies).
- `archive_on_reset`: optional, copy the rows of a log file to the `archived_*` tables before they are deleted when the file is read again from the start. Off by default, see [Raw lines and archive copies](#raw-lines-and-archive-copies).
- `services`: log files to read. Each entry sets the directory (`logrootdir`) and a regex for the file names (`fileregex`). Files are checked for every 30 seconds.

`logrootdir` in the example is a placeholder. Set it to the directory in which the probe writes its log (the directory `eth_probe` is started from when run with `nohup`). If the directory does not exist, marlinstash keeps running and logs `No files are read for this service` every 30 seconds till it does.

The `probe` service stores every `Msg log` line of `eth_probe` in the `msg_recvs` table, which is read by [receiverTicketingClient](https://github.com/marlinprotocol/receiverTicketingClient).

## Time in log lines
The probe writes the time in its log lines without a timezone, in the local time of the machine it runs on. marlinstash reads that time in the timezone of the machine it runs on itself, so the two have to agree. This is the case when both run on the same machine with the same `TZ`.

If the probe runs with another timezone (for example in a container that is on UTC while the host is not), set `log_timezone` to the timezone of the probe, as a name from the tz database like `"UTC"` or `"Asia/Kolkata"`.

Earlier versions always read the time as UTC. On a machine that is not on UTC that made `ts` in `msg_recvs` wrong by the UTC offset, and receiverTicketingClient counted the messages against the wrong epochs. After the upgrade new rows get the right time, rows stored before it keep the old one. Set `log_timezone: "UTC"` to keep the old behaviour.

Running the probe machine on UTC is still the simplest setup: with local time, the hour that repeats when daylight saving time ends can't be told apart.

## Raw lines and archive copies
marlinstash parses the log lines it reads and stores the ones it knows in `msg_recvs` (probe) and `msg_sends` (feeder). Two more kinds of rows can be stored, both are off by default:

- `store_entry_lines: true` stores every log line as it is in `entry_lines`, including the lines that are not parsed.
- `archive_on_reset: true` copies the rows of a log file to `archived_entry_lines`, `archived_msg_recvs` and `archived_msg_sends` when the file is read again from the start (marlinstash does this when a file is much smaller than the offset it has read up to, for example after it is truncated). With it off the rows are only deleted.

Nothing reads these tables, receiverTicketingClient reads only `msg_recvs`. `entry_lines` gets a row for every line read and grows faster than any other table, so turn these on only to keep the raw lines for debugging. The tables are created either way, and [retention](#retention) deletes from them the same way.

Earlier versions always stored both. After the upgrade no new rows are added to `entry_lines` and the `archived_*` tables, rows that are already there stay till retention deletes them or they are dropped by hand. Set both to `true` to keep the old behaviour.

## Retention
By default marlinstash never deletes anything. Every `Msg log` line is stored in `msg_recvs` (and every log line in `entry_lines` with `store_entry_lines`), so the database keeps growing till the disk is full.

To delete old rows, set `retention_days` in the config and restart marlinstash:
```
retention_days: 14
```
One minute after start and every hour after that, marlinstash deletes

- rows of `msg_recvs`, `msg_sends` and their `archived_*` tables with a log time (`ts`) older than `retention_days` days.
- rows of `entry_lines` and `archived_entry_lines` that were stored more than `retention_days` days ago. These tables have no time column, so a `stored_at` column is added to them when retention is first enabled. Rows that are already there are counted from that moment, so they are deleted `retention_days` days after retention is enabled, not immediately.

Things to know before enabling it:

- receiverTicketingClient reads `msg_recvs` for the epochs after the last one it submitted tickets for (normally the last 1-2 days) and for the last day for telemetry. `retention_days` has to cover the longest time the ticketing client may be stopped or behind. If rows of epochs that are not submitted yet are deleted, the client skips those epochs and no tickets are issued for them. 14 days is a safe value, and values below 3 are refused at start.
- The first run on a large database deletes a lot of rows in one go. Nothing is stored while it runs, marlinstash continues from the same place in the log files after it is done.
- Postgres does not return the space of deleted rows to the disk. It is reused for new rows, so the database stops growing. Run `VACUUM FULL` on the tables to shrink them.
- Setting `retention_days` back to 0 stops the deletes. The `stored_at` column stays.

Independent of retention, `msg_recvs` and `msg_sends` get an index on `ts` when this version first starts. On a large table this takes a while, and nothing is stored till it is done.

## Run
Run using
```
marlinstash --config /etc/marlinstash/config.yml
```

## Version
Check version using
```
marlinstash -v
```

## Tests
```
go test ./service/ ./db/
```
The tests in `db` need a Postgres database and are skipped unless `MARLINSTASH_TEST_DATABASE_URL` is set, for example `postgres://user:password@127.0.0.1:5432/dbname?sslmode=disable`. They work in a schema of their own and drop it at the end.
