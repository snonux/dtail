package fs

import (
	"context"
	"errors"

	"github.com/mimecast/dtail/internal/io/line"
	"github.com/mimecast/dtail/internal/lcontext"
	"github.com/mimecast/dtail/internal/regex"
)

// ErrReaderWorkerPanic marks a recovered panic in a FileReader-owned child
// goroutine. Callers must abort that read/session rather than retrying it as a
// transient filesystem or journal error.
var ErrReaderWorkerPanic = errors.New("file reader background worker panic")

// FileReader is the interface used on the dtail server to read/cat/grep/mapr...
// a file. Line delivery is processor-based (line.Processor); the historic
// channel-based reader entry point was removed once every read path migrated
// to the processor pipeline.
type FileReader interface {
	Start(ctx context.Context, ltx lcontext.LContext, processor line.Processor, re regex.Regex) error
	FilePath() string
	Retry() bool
}

// MaxCountReader is implemented by FileReaders that can tell a follow read
// that ended because it reached its max-count limit (lcontext.LContext) from
// one to retry. After such a read, Retry still reports true, but reading again
// would count the matches of the file from its beginning anew.
type MaxCountReader interface {
	// MaxCountReached reports how the last Start ended. It must not be called
	// while Start runs.
	MaxCountReached() bool
}
