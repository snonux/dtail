# Regex Matching

Agent notes, indexed in [AGENTS.md](../../AGENTS.md). Update this file with the code it describes.

Every tool filters lines with `regex.Regex.Match` (`internal/regex/regex.go`), which picks one of three ways, in this order:

1. A pattern equivalent to a plain substring uses `bytes.Contains` (`literalPattern`).
2. Every other pattern uses `linematch.Program` (`internal/regex/linematch`), a lazily built DFA in pure Go.
3. Package `regexp` answers for the patterns the DFA declines. `MatchString`, used for discovery and not for lines, always uses it.

**The line matcher:**
- It only answers whether a line contains a match, not where. Greediness, alternation order and submatches therefore do not matter, and it must not be used where they do.
- Patterns are compiled by `regexp/syntax`, so their meaning cannot drift from `regexp`. Invalid UTF-8 reads as U+FFFD one byte at a time, as in `regexp`; a literal prefix therefore ends before a U+FFFD.
- Characters that no instruction tells apart share a class (`buildClasses`), so a table row has a column per class, not per character. ASCII is looked up in an array, other characters by binary search.
- `Program` is shared and safe for concurrent use. The states live in a `matcher`, which is not; `Program.Match` takes one from a pool per call.
- Lines without the text every match starts with (`literalPrefix`) are rejected before the DFA runs.

**Bounds:** a matcher holds up to about 256 KiB of transitions and 256 KiB of state sets (`defaultLimits`). A full cache is emptied and its memory reused, so matching with a warm matcher does not allocate. A cache that filled after fewer than 10 characters per state means that the pattern thrashes: the program then declines for good and `regexp` takes over. `Compile` returns `ErrUnsupported` for programs of more than 4096 instructions, 256 classes, or too costly class derivation.

**Tests:** every pattern valid in Go must keep working with the same result, so `regexp` is the reference. `syntax_test.go` holds an example of every construct of Go's regex syntax with spelled-out results, and checks every Unicode class; `TestSyntaxTestsCoverEveryOperator` fails when Go adds an operator the table lacks. `TestMatchAgreesWithRegexpOnRandomPatterns` also runs with limits so tight that the cache is emptied all the time; `FuzzMatchAgreesWithRegexp` is the fuzz target. Compare speeds with `go test -run xx -bench MatchPatterns ./internal/regex`.
