# Interactive mode

In interactive mode a client keeps its SSH sessions open and reads commands from the terminal, so you can change a running filter or query without reconnecting. This guide covers the essentials; the [reference](./interactive-query-reference.md) has every detail.

![dtail-interactive](images/dtail-interactive.gif "Interactive dtail: reload, query and tail")

## When it is on

| Client | Interactive |
| --- | --- |
| `dtail` | By default on a terminal. `--no-interactive` turns it off. |
| `dmap` without a query | On a terminal it opens the [query builder](#the-dmap-query-builder). |
| `dcat`, `dgrep`, `dmap` with a query | Only with `--interactive-query`. The session then stays open after the workload has finished. |

Pipes, redirections, cron and scripts are never interactive unless you give `--interactive-query` (or `--control json`, see [Control channel for programs and agents](./agent-control.md)). Details: [reference, "Default"](./interactive-query-reference.md#default-on-for-dtail-in-a-terminal).

## The screen

The two rows at the bottom of the terminal are always there, in every client and in the query builder. The output scrolls above them and goes on while you type:

```
REMOTE|web01|100|1840|app.log|WARN|20261223-084531|timeout talking to db after 976ms
REMOTE|web03|100|1922|app.log|WARN|20261223-084532|timeout talking to db after 954ms
 LIVE  6 of 6 servers │ /var/log/app.log │ /WARN/ │ 2 lines/s       Enter pauses  Tab completes  ? helps
> /regex filters, : lists the commands
```

* The **status bar** says what the session does: `LIVE` (following), `READY` (the files are read, the session is open), `PAUSED`, `IDLE` (no files yet) or `NEW QUERY` (the builder), the servers that are connected, the files, and the filter or query.
* The **input row** below it is where you type. Type `:` to see the commands with what they do.
* Answers, listings and help open in a **panel** above the bar. The next line you enter, or Esc, closes it.

After a filter or query was changed, a line in the output shows where the new one starts. `--plain`, small terminals (below 40 columns or 10 rows) and `"StatusBarDisable": true` in the `Client` section of the config file keep the display without these rows. Details: [reference, "The screen"](./interactive-query-reference.md#the-screen).

## Commands

| Command | What it does |
| --- | --- |
| `:reload <flags>` | Changes the workload with the client's flags, e.g. `:reload --grep WARN`. |
| `:query <query>` | `dtail` and `dmap`: runs a MapReduce query on the session. Type the query without shell quoting. `:query` alone shows the running query. |
| `:tail [regex]` | `dtail`: goes back from a query to following lines, optionally with a new regex. |
| `/regex` | `dtail` and `dgrep`: shows only the lines matching the regex. `/` alone shows every line again. |
| `:files [paths]` | Reads other files. `:files` alone prints the current ones. |
| `:show` | Prints the current workload, files, regex or query, servers and sessions. |
| `:fields [table]` | Prints the tables, fields and sample values the servers found in the files. |
| `:probe` | Asks the servers for those fields now. |
| `:help` | Prints the commands, with examples for the client's mode. |
| `:quit` | Ends the session. |

`?` is short for `:help`, `q` for `:quit`, and the first letters of a command are enough (`:s` for `:show`). A mistyped command is answered with the one you probably meant. Details: [short forms](./interactive-query-reference.md#short-forms).

If a command is rejected (an unknown flag, a query that does not parse), the running workload goes on unchanged. Details: [reference, "Control commands"](./interactive-query-reference.md#control-commands).

## Keys

| Key | What it does |
| --- | --- |
| Enter on an empty line | Pauses the output, and resumes it on the next empty line. |
| Tab | Completes commands, flags, remote file paths inside `--files`, and queries. In a query it guides you through `from`, the table, `select`, `where`, `group by`, `order by` and `limit`, with the tables and fields of your logs. |
| Up, Down | Recall earlier lines. |
| Alt-E | Opens the line in your editor (`$VISUAL`, else `$EDITOR`). |
| Ctrl-C | Clears the line. On an empty line it prints statistics, pressed twice it ends the session. |
| Esc | Closes the panel. |
| Ctrl-L | Draws the screen again. |

`--edit-mode vi` adds vi keys. Details: [line editing and completion](./interactive-query-reference.md#line-editing-and-completion), [pausing](./interactive-query-reference.md#pausing-the-output), [colors](./interactive-query-reference.md#colors).

## `:reload` flags

| Client | Flags |
| --- | --- |
| all | `--files`, `--plain`, `--quiet`, `--timeout` |
| `dtail` following lines, `dgrep` | also `--grep`/`--regex`, `--before`, `--after`, `--max`, `--invert` |
| `dmap`, `dtail` running a query | also `--query` |
| `dmap` query builder | only `--files` |

Flags you do not give keep their value. Quote values as in a shell; nothing is expanded: `:reload --regex '\d+ ms'`. `--regex ''` clears the regex. Details: [reload flags](./interactive-query-reference.md#reload-flags), [quoting](./interactive-query-reference.md#quoting).

## Examples

Lines starting with `%` are typed at the shell, all other lines into the running client.

Change the filter of a running `dtail`, switch it to a query and back:

```console
% dtail --servers app01 --files /var/log/app.log --grep ERROR
:reload --grep WARN
:query from STATS select count($line) group by $hostname
:tail
```

Replace the query of a `dmap` that stays open:

```console
% dmap --servers app01 --files /var/log/app.log --interactive-query \
    --query 'from STATS select count($line) group by $hostname'
:query from STATS select count($line),avg(latency) group by $hostname
```

More examples, including a query built step by step with Tab: [reference, "Examples"](./interactive-query-reference.md#examples).

## The `dmap` query builder

![dmap-query-builder](images/dmap-query-builder.gif "The dmap query builder")

If you start `dmap` without a query on a terminal, it opens a query builder instead of failing:

```console
% dmap --servers app01 --files /var/log/app.log
```

```
 NEW QUERY  1 server │ /var/log/app.log                               Tab guides  Enter runs  ? helps
> from TABLE select FIELD, count(*) group by FIELD    (Tab says what comes next)
```

The line you type is the query. Tab guides you through it, and `:fields` lists what the files hold. Enter runs the query, and `dmap` exits with the result, as with `dmap --query`. `:quit` leaves without running anything. With `--no-interactive`, a missing query stays an error. Details: [reference, "The dmap query builder"](./interactive-query-reference.md#the-dmap-query-builder).

## See also

* [Reference](./interactive-query-reference.md): all rules and limits, and how it works (sessions, acknowledgements, compatibility).
* [Control channel for programs and agents](./agent-control.md): the same features as JSON requests, without a terminal.
* [DTail Query Language](./querylanguage.md) for the query syntax.
