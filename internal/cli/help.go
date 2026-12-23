package cli

import (
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
)

// helpAllFlag prints every flag of a command; -h prints its help page only.
const helpAllFlag = "help-all"

// helpFlag is one flag of a help page: its name, the placeholder of its
// value ("" for a switch) and what it does.
type helpFlag struct{ name, value, text string }

// helpGroup is the flags of a help page about one question.
type helpGroup struct {
	title string
	flags []helpFlag
}

// helpPage is what -h of one client prints: the flags most calls need, by
// what they are for. Every flag of the command is in --help-all.
type helpPage struct {
	purpose string
	usage   string
	// examples are command lines, each with what it does.
	examples [][2]string
	groups   []helpGroup
}

// The groups are shared by the clients that have them, so that a flag is
// described with the same words everywhere.
var (
	helpWhere = helpGroup{"Where to read", []helpFlag{
		{"servers", "LIST", "servers separated by commas, or a file with one per line; none reads local files"},
		{"files", "PATHS", "files separated by commas, wildcards allowed (quote them), or journal:UNIT"},
		{"user", "NAME", "SSH user (default: your own name)"},
		{"port", "PORT", "SSH port of the servers (default: 2222)"},
	}}
	helpFilter = helpGroup{"What to show", []helpFlag{
		{"grep", "REGEX", "only lines that match (--regex is the same)"},
		{"invert", "", "only lines that do not match"},
		{"before", "N", "also N lines before each match"},
		{"after", "N", "also N lines after each match"},
		{"max", "N", "stop reading a file after N matches"},
	}}
	helpTime  = helpFlag{"time", "RANGE", "only lines of a time range, e.g. 12:30..12:45, both ends included"}
	helpQuery = helpGroup{"Query", []helpFlag{
		{"query", "QUERY", "MapReduce query, see docs/querylanguage.md"},
		{"timeout", "SECONDS", "stop reading after this time"},
	}}
	helpOutput = helpGroup{"Output", []helpFlag{
		{"plain", "", "the lines as they are, without server and file"},
		{"quiet", "", "no messages of the client itself"},
		{"noColor", "", "no colors"},
	}}
	helpFilterTime = helpGroup{helpFilter.title, append(slices.Clone(helpFilter.flags), helpTime)}
	helpTimeOnly   = helpGroup{helpFilter.title, []helpFlag{helpTime}}
	helpQueryTime  = helpGroup{helpQuery.title, append(slices.Clone(helpQuery.flags), helpTime)}
	helpReadOutput = helpGroup{helpOutput.title, append(slices.Clone(helpOutput.flags),
		helpFlag{"progress", "", "how far the read is, on stderr"})}
	helpInteractive = helpGroup{"Interactive", []helpFlag{
		{"interactive-query", "", "keep the session open and take commands (:help lists them)"},
		{"edit-mode", "MODE", "keys of the line editor: emacs or vi"},
	}}
	helpInteractiveDefault = helpGroup{helpInteractive.title, []helpFlag{
		{"no-interactive", "", "take no commands from the terminal (:help lists them)"},
		helpInteractive.flags[1],
	}}
	helpInteractiveBoth = helpGroup{helpInteractive.title, append(slices.Clone(helpInteractive.flags),
		helpFlag{"no-interactive", "", "do not open the query builder without a query"})}
	helpConnection = helpGroup{"Connection and configuration", []helpFlag{
		{"trustAllHosts", "", "accept unknown host keys without asking"},
		{"key", "PATH", "SSH private key"},
		{"cfg", "PATH", "configuration file"},
		{"version", "", "print the version"},
	}}
)

var helpPages = map[string]helpPage{
	"dtail": {
		purpose: "follow log files on many servers",
		usage:   "dtail --servers LIST --files PATHS [--grep REGEX | --query QUERY]",
		examples: [][2]string{
			{"dtail --servers web1,web2 --files /var/log/app.log", "follow a file on two servers"},
			{"dtail --servers servers.txt --files '/var/log/*.log' --grep ERROR", "only the errors"},
		},
		groups: []helpGroup{helpWhere, helpFilter, helpQuery, helpOutput, helpInteractiveDefault, helpConnection},
	},
	"dgrep": {
		purpose: "search files on many servers",
		usage:   "dgrep --servers LIST --files PATHS --grep REGEX",
		examples: [][2]string{
			{"dgrep --servers web1,web2 --files /var/log/app.log --grep ERROR", "find the errors"},
			{"dgrep --files app.log.gz --grep 'timeout|refused' --before 2", "a local, compressed file"},
		},
		groups: []helpGroup{helpWhere, helpFilterTime, helpReadOutput, helpInteractive, helpConnection},
	},
	"dcat": {
		purpose: "print files of many servers",
		usage:   "dcat --servers LIST --files PATHS",
		examples: [][2]string{
			{"dcat --servers web1,web2 --files /etc/hostname", "a file of two servers"},
			{"dcat --plain --files app.log.zst", "a local, compressed file"},
		},
		groups: []helpGroup{helpWhere, helpTimeOnly, helpReadOutput, helpInteractive, helpConnection},
	},
	"dmap": {
		purpose: "count and group the log lines of many servers",
		usage:   "dmap --servers LIST --files PATHS [--query QUERY]",
		examples: [][2]string{
			{"dmap --servers servers.txt --files /var/log/app.log", "build the query step by step"},
			{"dmap --servers servers.txt --files /var/log/app.log \\\n" +
				"      --query 'from STATS select count($line) group by $hostname'", "run a query"},
		},
		groups: []helpGroup{helpWhere, helpQueryTime, helpReadOutput, helpInteractiveBoth, helpConnection},
	},
}

// bindHelp gives the client name its help page: -h prints it to stdout, a
// flag that does not parse is answered with where the help is instead of
// the list of every flag. It binds --help-all and returns what prints that
// list to stdout if the flag was given, reporting whether it did. A flag
// set without a page keeps the usage of the flag package.
func bindHelp(fs *flag.FlagSet, name string, argv []string, stdout io.Writer) func() bool {
	page, ok := helpPages[name]
	if !ok || fs.Lookup(helpAllFlag) != nil {
		return func() bool { return false }
	}
	all := fs.Bool(helpAllFlag, false, "Print every flag")
	fs.Usage = func() {
		if asksForHelp(argv) {
			page.write(stdout, name, fs)
			return
		}
		_, _ = fmt.Fprintf(fs.Output(), "Type %s -h for help, %s --%s for every flag.\n", name, name, helpAllFlag)
	}
	return func() bool {
		if !*all {
			return false
		}
		output := fs.Output()
		defer fs.SetOutput(output)
		fs.SetOutput(stdout)
		_, _ = fmt.Fprintf(stdout, "Usage of %s:\n", name)
		fs.PrintDefaults()
		return true
	}
}

// asksForHelp reports whether argv holds the flag -h or -help, which the
// flag package answers with the usage as it does an error.
func asksForHelp(argv []string) bool {
	for _, arg := range argv {
		switch arg {
		case "--":
			return false
		case "-h", "--h", "-help", "--help":
			return true
		}
	}
	return false
}

// write prints the page of the client name, whose flags are those of fs.
func (p helpPage) write(w io.Writer, name string, fs *flag.FlagSet) {
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s: %s\n\nUsage\n  %s\n\nExamples\n", name, p.purpose, p.usage)
	for _, example := range p.examples {
		fmt.Fprintf(&sb, "  %s\n      %s\n", example[0], example[1])
	}
	for _, group := range p.groups {
		fmt.Fprintf(&sb, "\n%s\n", group.title)
		for _, f := range group.flags {
			if fs.Lookup(f.name) == nil {
				continue
			}
			left := strings.TrimSpace("--" + dashedName(f.name) + " " + f.value)
			fmt.Fprintf(&sb, "  %-22s %s\n", left, f.text)
		}
	}
	fmt.Fprintf(&sb, "\nEvery flag: %s --%s\n", name, helpAllFlag)
	_, _ = io.WriteString(w, sb.String())
}
