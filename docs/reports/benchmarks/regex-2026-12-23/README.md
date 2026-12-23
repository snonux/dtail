# Evidence: regex matching, 2026-12-23

Raw data of [regex-matching-2026-12-23.md](../../regex-matching-2026-12-23.md).

- `results.csv`: every timed run. `cpu_s` is user plus system time of the client, plus that of `dserver` over SSH; for four clients it is `dserver` only. `sha256` is the hash of the output, so equal hashes in a case mean equal output. `grep` exits with 1 when no line matches.
- `generate_plain.py`, `generate_inputs.py`: the input generators (fixed seeds). The 100 MB `plain.log` is the first 100,000,000 bytes of the 500 MB file.
- `measure.py`: the throwaway harness as it was run, with its paths under `/tmp`. `before` is `bb56eaa`, `after` is `ef69a69`.
