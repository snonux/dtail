Selecting a Time Range
======================

`dgrep`, `dcat` and `dmap` read only the log lines of a time range with `--time`. An uncompressed file is not read whole for that: DTail opens it in the middle, looks at the timestamp there and so finds the range with a binary search.

```console
% dgrep --servers serverlist.txt --time 12:30 --regex ERROR --files "/var/log/app/*.log"
% dgrep --servers serverlist.txt --time 12:30..13:00 --regex ERROR --files "/var/log/app/*.log"
% dmap --servers serverlist.txt --time '2026-12-23 12:30..13:00' --files /var/log/dserver/dserver.log \
    --query 'from STATS select $hostname,max($goroutines) group by $hostname'
```

![time-range](images/time-range.gif "dgrep and dmap with --time")

The animation reads one minute, then half an hour, of a log with 1.5 million lines on each of six servers.

## Time ranges

| `--time` | Lines |
|----------|-------|
| `12:30` | From 12:30:00 to 12:30:59 today |
| `12:30:15` | Of that second |
| `12:30..13:00` | From 12:30:00 to 13:00:59 today |
| `12:30..`, `..13:00` | From 12:30:00 on; up to 13:00:59 today |
| `2026-12-20` | Of that day |
| `'2026-12-20 12:30..13:00'` | The end is on the day of the start |
| `'2026-12-20 23:30..2026-12-21 00:30'` | A range over midnight needs both dates |

* Both borders belong to the range, each with all the time it covers: `13:00` ends with 13:00:59.
* The forms of a time are `HH:MM`, `HH:MM:SS`, `YYYY-MM-DD`, `YYYY-MM-DD HH:MM[:SS]` (also with a `T` instead of the blank) and `YYYYMMDD-HHMMSS`.
* A time without a date is on the current day of each server.
* Times are compared as they are written in the log. A time zone in the log is ignored.

## Timestamps

DTail finds out by itself which of these formats a file uses, from its first lines:

| Example | Used by |
|---------|---------|
| `2026-12-23T12:30:05`, `2026-12-23 12:30:05` | ISO 8601, most log libraries |
| `20261223-123005`, `1223-123005` | DTail |
| `23/Dec/2026:12:30:05` | Apache and nginx access logs |
| `2026/12/23 12:30:05` | nginx error logs, Go |
| `Dec 23 12:30:05` | syslog |

* The timestamp may be anywhere in the first 256 bytes of a line. In a file whose lines start with it, only a timestamp at the start counts.
* A timestamp without a year is taken to be of the last twelve months before the file was last written.
* Add other formats with [`Server.TimestampFormats`](server-configuration.md).
* A line without a timestamp, for example of a stack trace, belongs to the last line with one.
* If no line has a timestamp, nothing is printed, and `dcat` and `dgrep` exit with status 2.

## What to expect

* Line numbers count from the first line of the range, not from the start of the file. `--before` and `--after` show only lines of the range, too.
* Lines may be up to one minute out of order, as with several threads writing one log. Lines that are further off can be missed. DTail reads the whole file when it notices that the file is not in the order of time.
* `.gz` and `.zst` files and standard input are read from their start up to the end of the range.
* For a `csv` file, `dmap` always reads the header line, also after blank lines.
* For `journal:` targets, `journalctl` selects the range.
* An older `dserver` does not know time ranges. The client refuses to read from it and says that the server has to be updated.
* `dtail` follows new lines and has no `--time`. A `:reload` keeps the range of the session.
