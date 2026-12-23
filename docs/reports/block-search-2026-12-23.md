# Searching whole blocks: before and after, 2026-12-23

`dgrep` now searches blocks of many lines at once. Plain-text patterns run 2 to 3 times faster, and `ERROR|WARN` and `(?i)failed` about 2 times, on top of the [faster regex matching](regex-matching-2026-12-23.md) of the same day. `dmap` runs 1.7 times faster when few lines belong to its table, and unchanged when all do. The output was byte-identical in every case.

One case is slower: `[0-9]+ ms$` on 8 KB lines of random letters and digits (0.29 instead of 0.25 s).

## Method

- Before: `e4c5b55`. After: this change. Go 1.27.5, no PGO, same host, inputs and harness as in the [regex matching report](regex-matching-2026-12-23.md#method).
- Each case ran 5 to 21 times per build, in alternating order. Tables show medians in seconds. Runs on this VM vary by about 20%, so differences below that are noise.

## dgrep and dcat, 500 MB

| Case | Before | After | Speed-up |
| --- | ---: | ---: | ---: |
| `zzzNOTTHERE` (no match) | 0.27 | 0.09 | 3.1x |
| `ERROR.*database` | 0.30 | 0.11 | 2.7x |
| `ERROR` | 0.25 | 0.11 | 2.3x |
| `^2024-12-28 23:59` | 0.25 | 0.14 | 1.8x |
| `user99[0-9]+ in` | 0.38 | 0.22 | 1.7x |
| `\|10\.99\.[0-9]+\.7\|` | 0.46 | 0.29 | 1.6x |
| `INFO` (80% of lines match) | 0.49 | 0.47 | unchanged |
| `dcat` of the whole file | 0.48 | 0.44 | unchanged |

## dgrep, patterns that need the regex engine, 100 MB

| Pattern | Before | After | Speed-up | GNU grep |
| --- | ---: | ---: | ---: | ---: |
| `ERROR\|WARN` | 0.24 | 0.10 | 2.3x | 0.04 |
| `(?i)failed` | 0.25 | 0.13 | 1.9x | 0.08 |
| `timeout\|refused\|reset` | 0.25 | 0.21 | 1.2x (noise range) | 0.12 |
| `[0-9]{5}x[0-9]` | 0.25 | 0.21 | 1.2x (noise range) | 0.09 |
| `[a-z]+:4242 ` | 0.24 | 0.21 | 1.1x (noise range) | 0.09 |
| `\b10\.\d+\.\d+\.7\b` | 0.24 | 0.22 | unchanged | 0.26 |
| `[0-9]+ ms$` | 0.23 | 0.22 | unchanged | 0.13 |

For plain text, `dgrep` is now as fast as GNU grep 3.11: 0.027 against 0.033 s for `ERROR`, and 0.023 against 0.025 s without a match.

## Other inputs and options, 100 MB

| Case | Before | After | Speed-up |
| --- | ---: | ---: | ---: |
| 11-byte lines, `77\|99$` | 0.56 | 0.26 | 2.2x |
| `--invert`, `INFO\|DEBUG` | 0.14 | 0.08 | 1.7x |
| `--max 100`, `(?i)failed` | 0.023 | 0.016 | 1.5x |
| gzip file, `ERROR\|WARN` | 0.72 | 0.53 | 1.4x |
| Cyrillic and Japanese text, `(?i)ОШИБКА\|エラー$` | 0.50 | 0.38 | 1.3x |
| JSON, `"status": 5\d\d\|"level": "ERROR"` | 0.25 | 0.21 | 1.2x (noise range) |
| `--before 2 --after 2`, `[0-9]+ ms$` | 0.27 | 0.26 | unchanged |
| 8 KB lines of random letters and digits, `[0-9]+ ms$` | 0.25 | 0.29 | 0.86x, slower |

The last case is slower in every comparison, by 5 to 15%. It is still 8 times faster than before the regex matching work (2.48 s).

## dmap

| Case | Before | After | Speed-up |
| --- | ---: | ---: | ---: |
| 1% of the lines belong to the table, 100 MB | 0.118 | 0.071 | 1.7x |
| The same over SSH | 0.136 | 0.112 | 1.2x (noise range) |
| Every line belongs to the table, 100 MB | 0.42 | 0.42 | unchanged |

When every line belongs to the table, finding the lines takes about 15% of the CPU time. The rest is reading their fields and aggregating them.

## Over SSH, 100 MB

| Case | Before | After | Speed-up |
| --- | ---: | ---: | ---: |
| `dgrep` `ERROR\|WARN` | 0.30 | 0.17 | 1.7x |
| `dgrep` `ERROR\|WARN`, four clients at once | 0.53 | 0.30 | 1.8x |
| `dgrep` `(?i)failed` | 0.27 | 0.17 | 1.6x |
| `dgrep` `[0-9]+ ms$` | 0.27 | 0.26 | unchanged |
| `dgrep` `ERROR` | 0.08 | 0.07 | unchanged |
| `dgrep` `INFO` | 0.22 | 0.24 | unchanged (noise range) |

`dgrep` `INFO` was repeated 21 times: 0.213 against 0.222 s.

## dtail following a file, 50 MB appended at once

`dtail` still filters line by line, but gains from the faster matcher.

| Pattern | Before | After | Speed-up |
| --- | ---: | ---: | ---: |
| `(?i)failed` | 0.20 | 0.14 | 1.4x |
| `ERROR\|WARN` | 0.20 | 0.15 | 1.3x |
| `ERROR` | 0.11 | 0.10 | unchanged |

About 0.1 s of each run is fixed waiting.

## Correctness

- All existing unit tests pass unchanged. Of the 119 integration tests, 118 passed with three groups running at the same time. `TestPTYHarnessFailsOnWaitForTimeout`, a timing test of the terminal harness, failed under that load and passed three times on its own.
- New tests compare the block search with `regexp` for more than 10,000 random patterns, and block reads with line-by-line filtering for random texts, read sizes, line limits and `--before`/`--after`/`--max`.

## What comes next

Patterns such as `[0-9]+ ms$` contain text that every match needs (` ms`). Searching for that text first is the next step, and `--before`, `--after` and `--max` follow.

The raw data is in [benchmarks/block-search-2026-12-23](benchmarks/block-search-2026-12-23/README.md).
