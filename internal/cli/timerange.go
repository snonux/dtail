package cli

import (
	"flag"

	"github.com/mimecast/dtail/internal/config"
	"github.com/mimecast/dtail/internal/logtime"
)

// BindTimeRangeFlag registers --time of the clients that read files once.
func BindTimeRangeFlag(fs *flag.FlagSet, args *config.Args) {
	fs.Func("time", "Read only lines with a timestamp in a time range: TIME, FROM..TO, FROM.. or ..TO, borders included. "+
		"A time is HH:MM[:SS] (today), YYYY-MM-DD or 'YYYY-MM-DD HH:MM[:SS]', as written in the log",
		func(value string) (err error) {
			args.TimeRange, err = logtime.ParseRange(value)
			return err
		})
}
