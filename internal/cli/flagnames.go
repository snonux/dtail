package cli

import (
	"flag"
	"strings"
	"unicode"
)

// BindFlagNames gives every flag of fs whose name has capitals a second
// name in the style of the others, words separated by dashes: --no-color for
// --noColor. Both set the same value. Call it once all flags are bound.
func BindFlagNames(fs *flag.FlagSet) {
	var mixed []*flag.Flag
	fs.VisitAll(func(f *flag.Flag) {
		if dashed := dashedName(f.Name); dashed != f.Name && fs.Lookup(dashed) == nil {
			mixed = append(mixed, f)
		}
	})
	for _, f := range mixed {
		fs.Var(f.Value, dashedName(f.Name), "Same as --"+f.Name)
	}
}

// dashedName returns the flag name with words separated by dashes instead
// of by capitals.
func dashedName(name string) string {
	var sb strings.Builder
	for i, r := range name {
		if unicode.IsUpper(r) && i > 0 {
			sb.WriteByte('-')
		}
		sb.WriteRune(unicode.ToLower(r))
	}
	return sb.String()
}
