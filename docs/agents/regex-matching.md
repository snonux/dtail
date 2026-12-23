# Regex Matching

Agent notes, indexed in [AGENTS.md](../../AGENTS.md). Update this file with the code it describes.

Reads of whole files (`dgrep`, `dmap`, `dcat`) search blocks of many lines at once with `regex.LineSearch` (`internal/regex/linesearch.go`). Follow reads and `journal:` targets filter line by line with `regex.Regex.Match` (`internal/regex/regex.go`). Both select the same lines and pick one of three ways, in this order:

1. A pattern equivalent to a plain substring uses `bytes.Contains`, or `bytes.Index` over the block (`literalPattern`). A literal with a newline never matches a line, so it goes line by line instead of finding text across lines.
2. Every other pattern uses `linematch.Program` (`internal/regex/linematch`), a lazily built DFA in pure Go.
3. Package `regexp` answers for the patterns the DFA declines. `MatchString`, used for discovery and not for lines, always uses it.

**The line matcher:**
- It only answers whether a line contains a match, not where. Greediness, alternation order and submatches therefore do not matter, and it must not be used where they do.
- Patterns are compiled by `regexp/syntax`, so their meaning cannot drift from `regexp`. Invalid UTF-8 reads as U+FFFD one byte at a time, as in `regexp`; a literal prefix therefore ends before a U+FFFD.
- Characters that no instruction tells apart share a class (`buildClasses`), so a table row has a column per class, not per character. ASCII is looked up in an array, other characters by binary search.
- `Program` is shared and safe for concurrent use. The states live in a `matcher`, which is not; `Program.Match` takes one from a pool per call.
- Required texts (`required.go`): `requiredTexts` derives up to four texts of which every match contains one, such as ` ms` for `[0-9]+ ms$` or `ERROR` and `WARN` for `ERROR|WARN`. Lines without any are rejected before the DFA runs; where containing one is all it takes (`sufficient`), it never runs. A text that is missing here only costs speed, a text that is not required loses lines, so return none when in doubt. Case-insensitive text yields none.
- `Finder` searches a block for the required texts, each by its rarest byte (`commonness` is a guess for logs), and matches only the lines that hold one. It adds up the cost and gives up for the rest of the read when reading every line is likely faster (`judge`), for example when every line holds the text.
- A pattern beginning with `^` and text checks the start of every line for that text (`literalPrefix`) instead, which is faster. Unanchored patterns fall back to searching for their prefix when the finder gives up.

- `Program.FindLine` reads a block without stopping between lines. A newline has a column of its own (`endOfLine`): it ends the text for the assertions and leads back to the start state. A block is one call, so take care that nothing in it costs time per line.
- While characters keep the automaton in one state, the matcher only looks for the one that leaves it (`worthSkipping`): the lookups do not wait for each other, which makes long stays 2-3 times faster. Short stays cost more than they save, so it pauses after them. Measure text with short stays too (random letters and digits) when changing this.
- Bytes of longer characters have the column `multiByte`, which is never filled in, so that the inner loop needs no test for them.

**Block reads:** `lineBlockReader` (`internal/io/fs/lineblock.go`) reads blocks of whole lines of up to 256 KiB, or longer for a longer line, but never more than a line of `MaxLineLength` and its newline, so that no line in a block needs a length check. It passes on whatever one read returned, so lines of a pipe are not held back. `filteringProcessor.processBlock` numbers the lines by counting newlines between the selected ones, and checks for cancellation at every selected line. With `--before`, `--after` or `--max`, `processBlockWithContext` handles only the matching lines, the lines after them and the last `--before` lines in front of a match or the end of the block; those are the only ones copied. Longer lines, which are cut, and a last line without a newline take `processLine`.

**Bounds:** a matcher holds up to about 256 KiB of transitions and 256 KiB of state sets (`defaultLimits`). A full cache is emptied and its memory reused, so matching with a warm matcher does not allocate. A cache that filled after fewer than 10 characters per state means that the pattern thrashes: the program then declines for good and `regexp` takes over. `Compile` returns `ErrUnsupported` for programs of more than 4096 instructions, 256 classes, or too costly class derivation.

**Tests:** every pattern valid in Go must keep working with the same result, so `regexp` is the reference. `syntax_test.go` holds an example of every construct of Go's regex syntax with spelled-out results, and checks every Unicode class; `TestSyntaxTestsCoverEveryOperator` fails when Go adds an operator the table lacks. `TestMatchAgreesWithRegexpOnRandomPatterns` also runs with limits so tight that the cache is emptied all the time; `FuzzMatchAgreesWithRegexp` is the fuzz target. `TestLineSearchOnRandomPatterns`, `TestFindLineAgreesWithRegexpOnRandomPatterns` and `FuzzFindLineAgreesWithRegexp` do the same for blocks, and `TestSnapshotReadFiltersBlocksLikeLines` compares block reads with line-by-line filtering for random texts, line limits and contexts. Compare speeds with `go test -run xx -bench 'MatchPatterns|LineSearch' ./internal/regex`.
