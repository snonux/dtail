// Package linematch reports whether a line contains a match of a regular
// expression, and nothing else: no match position and no submatches. Leaving
// those out allows a deterministic automaton with one table lookup per input
// character, where package regexp simulates or backtracks through the program.
//
// The pattern is parsed and compiled by regexp/syntax, so its meaning is the
// one of package regexp, including the treatment of invalid UTF-8.
package linematch
