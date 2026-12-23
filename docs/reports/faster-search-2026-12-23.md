# Faster searching, all steps: before and after, 2026-12-23

`dgrep` with a regular expression is now 11 to 64 times faster than before this work, and about as fast as GNU grep or faster for most patterns measured. Plain-text searches are about 2 to 3 times faster, `dtail` 5 to 9 times when it follows a file with a regular expression. `dmap` is 1.7 times faster when few lines belong to its table and unchanged when all do. The output was byte-identical in every case.

| Step | What it does | Report |
| --- | --- | --- |
| 1 | Matches lines with a lazily built DFA instead of package `regexp` | [regex matching](regex-matching-2026-12-23.md) |
| 2 | Searches blocks of many lines at once | [block search](block-search-2026-12-23.md) |
| 3 | Searches for text a match requires, such as ` ms` in `[0-9]+ ms$`, and matches only the lines with it | this one |
| 4 | Uses the block search with `--before`, `--after` and `--max` too | this one |

## Method

- Before: `bb56eaa`. After: all four steps, without the `--time` option that was merged at the same time. Go 1.27.5, no PGO, same host, inputs and harness as in the [first report](regex-matching-2026-12-23.md#method), GNU grep 3.11.
- Each case ran 5 to 25 times per build, in alternating order. Tables show medians in seconds. Runs on this VM vary by up to 20%.

## dgrep, 100 MB

| Pattern | Before | After | Speed-up | GNU grep |
| --- | ---: | ---: | ---: | ---: |
| `ERROR\|WARN` | 1.890 | 0.030 | 64x | 0.038 |
| `[0-9]+ ms$` | 1.652 | 0.028 | 60x | 0.108 |
| `[a-z]+:4242 ` | 1.653 | 0.036 | 46x | 0.077 |
| `[0-9]{5}x[0-9]` | 1.805 | 0.065 | 28x | 0.072 |
| `(?i)failed` | 1.487 | 0.110 | 14x | 0.066 |
| `timeout\|refused\|reset` | 2.037 | 0.177 | 11x | 0.106 |
| `\b10\.\d+\.\d+\.7\b` | 2.012 | 0.187 | 11x | 0.241 |
| `ERROR.*database` | 0.099 | 0.030 | 3.4x | 0.071 |
| `zzzNOTTHERE` (no match) | 0.053 | 0.021 | 2.5x | 0.022 |
| `^2024-12-28 23:59` | 0.072 | 0.030 | 2.4x | 0.046 |
| `ERROR` | 0.053 | 0.024 | 2.2x | 0.029 |
| `user99[0-9]+ in` | 0.098 | 0.047 | 2.1x | 0.071 |
| `INFO` (80% of lines match) | 0.112 | 0.082 | 1.4x | 0.091 |

GNU grep is still about 1.7 times faster for case-insensitive words and for several common words, because it searches for all of them at once.

`dcat` of 500 MB took 0.32 instead of 0.39 s.

## Options, 100 MB

| Case | Before | After | Speed-up | Step 4 alone |
| --- | ---: | ---: | ---: | ---: |
| `[0-9]+ ms$ --before 2 --after 2` | 1.794 | 0.033 | 55x | 3.9x |
| `ERROR\|WARN --before 2 --after 2` | 1.984 | 0.054 | 37x | 1.7x |
| `(?i)failed --after 3` | 1.422 | 0.113 | 13x | 1.1x (noise range) |
| `INFO\|DEBUG --invert` | 0.577 | 0.052 | 11x | |
| `ERROR --before 5` | 0.085 | 0.035 | 2.4x | 2.3x |
| `ERROR --after 5` | 0.066 | 0.029 | 2.2x | 1.5x |
| `ERROR --max 5000` | 0.032 | 0.016 | 2.0x | 1.5x |
| `INFO --before 1 --after 1` (nearly every line) | 0.116 | 0.107 | unchanged | unchanged |

`INFO --before 1`, which also prints nearly every line, got 5 to 9% slower in step 4 (0.098 to 0.107 s).

## Other inputs, 100 MB

| Case | Before | After | Speed-up |
| --- | ---: | ---: | ---: |
| 11-byte lines, `77\|99$` | 2.469 | 0.223 | 11x |
| 8 KB lines, `[0-9]+ ms$` | 1.995 | 0.244 | 8.2x |
| Cyrillic and Japanese text, `(?i)ОШИБКА\|エラー$` | 2.133 | 0.286 | 7.5x |
| gzip file, `ERROR\|WARN` | 2.137 | 0.413 | 5.2x |
| JSON, `"status": 5\d\d\|"level": "ERROR"` | 0.456 | 0.163 | 2.8x |

## Over SSH, 100 MB

| Case | Before | After | Speed-up |
| --- | ---: | ---: | ---: |
| `dgrep` `[0-9]+ ms$` | 1.602 | 0.056 | 29x |
| `dgrep` `ERROR\|WARN` | 1.726 | 0.061 | 28x |
| `dgrep` `ERROR\|WARN`, four clients at once | 3.630 | 0.141 | 26x |
| `dgrep` `(?i)failed` | 1.360 | 0.135 | 10x |
| `dgrep` `ERROR` | 0.063 | 0.052 | 1.2x |
| `dgrep` `INFO` (80% of lines match) | 0.162 | 0.161 | unchanged |

For the four clients, `dserver` used 0.27 instead of 7.30 s of CPU time. The servers need the upgrade; a new client alone changes nothing for remote files.

## dtail and dmap

| Case | Before | After | Speed-up |
| --- | ---: | ---: | ---: |
| `dtail` `ERROR\|WARN`, 50 MB appended at once | 0.928 | 0.106 | 8.7x |
| `dtail` `(?i)failed`, 50 MB appended at once | 0.701 | 0.139 | 5.1x |
| `dtail` `ERROR`, 50 MB appended at once | 0.102 | 0.101 | unchanged |
| `dmap`, 1% of the lines in the table | 0.097 | 0.058 | 1.7x |
| `dmap`, 1% of the lines in the table, over SSH | 0.109 | 0.092 | 1.2x |
| `dmap`, every line in the table | 0.350 | 0.345 | unchanged |

About 0.1 s of each `dtail` run is fixed waiting. When every line belongs to the table, `dmap` spends its time reading and aggregating fields.

## Correctness

- Existing regular expressions keep working with the same results, without a flag. No existing test was changed.
- All unit tests (`go test -race -shuffle=on ./...`) pass on this change together with master (`3e55a06`), and 125 of 126 integration tests passed in the full run. The other one, `TestDServerScheduledRetryAfterFailure`, passed when repeated. It fails now and then on master too (3 of 30 runs): `dserver` can shut down before it logs the failed job.
- `TestDJournalExtendedWithServer/RetryFirstFailureThenSuccess` failed in many runs, also on master and on `bb56eaa`: after SIGTERM, `dtail` waited for its last output to be read until its forced exit 5 s later. It now waits at most 2 s after a signal, and as long as needed otherwise. The test then passed 10 of 10 times.
- New tests compare the search with `regexp` for more than 10,000 random patterns, and reading in blocks with line-by-line filtering, also for 36 combinations of `--before`, `--after` and `--max`.
- `TestPTYHarnessFailsOnWaitForTimeout`, which the earlier reports list as failing under load, failed because the tests were started with `nohup`. It passes without it.

The raw data is in [benchmarks/faster-search-2026-12-23](benchmarks/faster-search-2026-12-23/README.md).
