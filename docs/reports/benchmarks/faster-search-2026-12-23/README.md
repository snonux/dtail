# Evidence: faster searching, all steps, 2026-12-23

Raw data of [faster-search-2026-12-23.md](../../faster-search-2026-12-23.md), in the format of the [regex matching](../regex-2026-12-23/README.md) data. The inputs are the same.

| File | `before` | `after` |
| --- | --- | --- |
| `total.csv` | `bb56eaa`, before all steps | all four steps |
| `step3.csv` | step 2 | step 3, searching for required text |
| `step4.csv` | step 3 | step 4, block search with `--before`, `--after` and `--max` |

`measure.py` is the throwaway harness, with its paths under `/tmp`.
