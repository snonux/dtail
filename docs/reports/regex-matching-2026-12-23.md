# Faster regex matching: before and after, 2026-12-23

Patterns that need a regex engine now run 6 to 9 times faster in `dgrep`, locally and over SSH, and 4 to 6 times faster when `dtail` follows a file. Plain-text patterns, `dcat` and `dmap` are unchanged within the measurement noise. The output was byte-identical in every case.

This covers step 1 of the regex work: package `regexp` replaced by a lazily built DFA for matching lines (see [Regex Matching](../agents/regex-matching.md)). Lines are still read one by one.

## Method

- Before: `bb56eaa`. After: `ef69a69`. Both built with `make build`, Go 1.27.5, no PGO.
- Host: 4 vCPUs, Intel Xeon 2.10 GHz, 15 GiB memory, Ubuntu 24.04 cloud VM, otherwise idle.
- Input: generated logs of 100 MB, or 500 MB for the fast patterns. The files were in the page cache, so this measures CPU work and not the disk.
- Each case ran 5 to 9 times per build, in alternating order. Tables show medians. Runs on this VM vary by about 20%, so differences below that are noise.
- SSH runs used one `dserver` per build over loopback.
- GNU grep 3.11 ran with `LC_ALL=C.UTF-8`.

## dgrep, patterns that need the regex engine

100 MB, 917,423 lines, serverless, in seconds.

| Pattern | Before | After | Speed-up | GNU grep |
| --- | ---: | ---: | ---: | ---: |
| `timeout\|refused\|reset` | 2.70 | 0.29 | 9.4x | 0.16 |
| `[0-9]{5}x[0-9]` | 2.23 | 0.24 | 9.1x | 0.10 |
| `ERROR\|WARN` | 2.18 | 0.24 | 9.0x | 0.05 |
| `[0-9]+ ms$` | 2.23 | 0.27 | 8.4x | 0.13 |
| `[a-z]+:4242 ` | 2.29 | 0.29 | 8.0x | 0.10 |
| `\b10\.\d+\.\d+\.7\b` | 2.32 | 0.31 | 7.5x | 0.27 |
| `(?i)failed` | 1.65 | 0.25 | 6.6x | 0.10 |

The time no longer depends much on the pattern: all seven take 0.24 to 0.31 s. GNU grep is still up to 5 times faster, because it does not look at every line.

## dgrep and dcat, cases that were already fast

500 MB, 4,588,000 lines, serverless, in seconds.

| Case | Before | After | Speed-up |
| --- | ---: | ---: | ---: |
| `ERROR.*database` | 0.47 | 0.30 | 1.6x |
| `^2024-12-28 23:59` | 0.37 | 0.25 | 1.5x |
| `user99[0-9]+ in` | 0.51 | 0.37 | 1.4x |
| `\|10\.99\.[0-9]+\.7\|` | 0.55 | 0.46 | 1.2x (noise range) |
| `ERROR` | 0.34 | 0.30 | 1.2x (noise range) |
| `zzzNOTTHERE` (no match) | 0.30 | 0.29 | unchanged |
| `INFO` (80% of lines match) | 0.61 | 0.65 | unchanged (noise range) |
| `dcat` of the whole file | 0.54 | 0.50 | unchanged |

An earlier revision of this change made plain-text patterns and `dcat` about 10% slower, because a larger struct was copied for every line. These measurements found it, and `ef69a69` fixed it.

## Other inputs and options

100 MB each, `dgrep`, serverless, in seconds.

| Case | Before | After | Speed-up | GNU grep |
| --- | ---: | ---: | ---: | ---: |
| 8 KB lines, `[0-9]+ ms$` | 2.48 | 0.27 | 9.3x | 0.53 |
| 11-byte lines, `77\|99$` | 2.88 | 0.59 | 4.9x | 0.27 |
| Cyrillic and Japanese text, `(?i)ОШИБКА\|エラー$` | 2.56 | 0.56 | 4.6x | 0.28 |
| JSON, `"status": 5\d\d\|"level": "ERROR"` | 0.54 | 0.23 | 2.4x | 0.15 |
| gzip file, `ERROR\|WARN` | 2.55 | 0.70 | 3.7x | |
| `--before 2 --after 2`, `[0-9]+ ms$` | 2.12 | 0.27 | 7.9x | |
| `--max 100`, `(?i)failed` | 0.12 | 0.02 | 5.5x | |
| `--invert`, `INFO\|DEBUG` | 0.61 | 0.18 | 3.4x | |

Very short lines gain less, since reading each line costs more than matching it. For gzip, most of the remaining time is decompression.

## Over SSH

100 MB, in seconds. CPU is client plus `dserver`; for four clients it is `dserver` alone.

| Case | Before | After | Speed-up | CPU before | CPU after |
| --- | ---: | ---: | ---: | ---: | ---: |
| `dgrep` `[0-9]+ ms$` | 1.91 | 0.22 | 8.7x | 1.89 | 0.24 |
| `dgrep` `ERROR\|WARN` | 2.33 | 0.28 | 8.3x | 2.42 | 0.34 |
| `dgrep` `(?i)failed` | 1.71 | 0.28 | 6.2x | 1.71 | 0.28 |
| `dgrep` `ERROR\|WARN`, four clients at once | 4.21 | 0.53 | 7.9x | 8.47 | 1.06 |
| `dgrep` `ERROR` | 0.10 | 0.08 | unchanged | 0.11 | 0.10 |
| `dgrep` `INFO` | 0.23 | 0.22 | unchanged | 0.61 | 0.63 |
| `dmap` `from STATS ... group by hostname` | 0.40 | 0.43 | unchanged | 0.41 | 0.44 |

The lines are matched by `dserver`, so the saved CPU time is saved on the production servers. They need the upgrade; a new client alone changes nothing for remote files.

## dtail following a file

Time to print the matches of 50 MB appended at once, serverless, in seconds.

| Pattern | Before | After | Speed-up |
| --- | ---: | ---: | ---: |
| `ERROR\|WARN` | 1.05 | 0.18 | 5.8x |
| `(?i)failed` | 0.82 | 0.20 | 4.0x |
| `ERROR` | 0.11 | 0.11 | unchanged |

About 0.1 s of each run is fixed waiting, since `dtail` checks the end of a file every 100 ms.

## Memory and start-up

- Peak memory of `dgrep` is unchanged at about 15 MB.
- Peak memory of `dserver` over all SSH cases was 34 MB, against 29 MB before.
- Matching allocates nothing per line once the states of the DFA exist. A state cache holds up to about 512 KiB.
- Preparing a pattern takes about 10 µs instead of 2 µs, and about 0.26 ms for a large Unicode class such as `\pL`. That happens once per pattern on the client and once per read command on the server.

## Every regex in the code base

| Use | Runs per | Finding |
| --- | --- | --- |
| Line filter of `dgrep`, `dtail` and `journal:` reads | line | The bottleneck, fixed here |
| Table filter of `dmap` (`\|MAPREDUCE:STATS\|`) | line | Always a plain-text search, checked with over 32,000 table names; only a name with U+FFFD needs an engine. About 15% of `dmap` CPU time |
| Read permissions (`internal/sessionuser`) | file and rule | About 0.4 µs each, left on `regexp` |
| Server list filter (`internal/discovery`) | server | About 0.1 µs each, left on `regexp` |
| Shared-read log redaction, color configuration, Tab completion | command, setting or keypress | Not on a path that handles log lines |

The `dmap` log formats, `where` clauses and functions use no regexes. `journal:` reads use the same matcher but were not timed.

## Correctness

- All existing unit and integration tests pass unchanged. Two integration tests failed once while three groups ran at the same time under load; they passed alone and when their group ran again without the load.
- New tests hold an example of every construct of Go's regex syntax, every Unicode category and script, and more than 10,000 random patterns compared with `regexp`.

## What comes next

Searching whole buffers instead of single lines is the next step. It is what plain-text patterns and `dmap` need to get faster, and what separates `dgrep` from GNU grep now.

The raw data is in [benchmarks/regex-2026-12-23](benchmarks/regex-2026-12-23/README.md).
