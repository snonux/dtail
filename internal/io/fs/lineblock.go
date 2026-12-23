package fs

import (
	"bytes"
	"errors"
	"io"
)

const (
	// lineBlockSize is how much a snapshot read searches at once. It fits into
	// the L2 cache together with what the search needs.
	lineBlockSize = 256 * 1024
	// maxEmptyReads is how often in a row a source may return neither data
	// nor an error, as in bufio.Scanner.
	maxEmptyReads = 100
)

// lineBlockReader reads its source in blocks of whole lines. It never waits
// for a full block: whatever whole lines a read returned are the next block,
// so the lines of a slow source (a pipe) arrive as they are written.
type lineBlockReader struct {
	source io.Reader
	// buf[:size] was read and not dropped yet, buf[:used] was returned.
	buf        []byte
	used, size int
	// maxSize bounds buf: a line of the longest length and its newline.
	maxSize int
	err     error
}

// newLineBlockReader returns a reader that starts in buf and only grows out of
// it for a longer line, up to maxSize bytes.
func newLineBlockReader(source io.Reader, buf []byte, maxSize int) *lineBlockReader {
	return &lineBlockReader{
		source:  source,
		buf:     buf[:min(lineBlockSize, maxSize, len(buf))],
		maxSize: maxSize,
	}
}

// next returns the next block, which is only valid until the next call. If
// wholeLines is true, it consists of lines of up to maxSize bytes with their
// newlines. Otherwise it holds no newline: it is either maxSize bytes of a
// longer line, or the rest of the input. It is empty when nothing is left, see
// readError.
func (r *lineBlockReader) next() (block []byte, wholeLines bool) {
	r.size = copy(r.buf, r.buf[r.used:r.size])
	r.used = 0
	searched := 0
	for {
		if i := bytes.LastIndexByte(r.buf[searched:r.size], '\n'); i >= 0 {
			r.used = searched + i + 1
			return r.buf[:r.used], true
		}
		searched = r.size
		if r.err != nil || r.size == r.maxSize {
			r.used = r.size
			return r.buf[:r.used], false
		}
		if r.size == len(r.buf) {
			r.grow()
		}
		r.read()
	}
}

// unread makes the last n bytes of the block next returned the start of the
// next one.
func (r *lineBlockReader) unread(n int) {
	r.used -= n
}

// readError returns the error that ended the input, nil for its regular end.
func (r *lineBlockReader) readError() error {
	if r.err == io.EOF { //nolint:errorlint // A wrapped EOF is a failure, as in bufio.Scanner.
		return nil
	}
	return r.err
}

func (r *lineBlockReader) grow() {
	size := r.maxSize
	if len(r.buf) <= size/2 {
		size = 2 * len(r.buf)
	}
	if size <= cap(r.buf) {
		r.buf = r.buf[:size]
		return
	}
	buf := make([]byte, size)
	copy(buf, r.buf[:r.size])
	r.buf = buf
}

// read reads once into the free part of buf.
func (r *lineBlockReader) read() {
	for range maxEmptyReads {
		n, err := r.source.Read(r.buf[r.size:])
		if n < 0 || n > len(r.buf)-r.size {
			r.err = errors.New("read returned an impossible count")
			return
		}
		r.size += n
		r.err = err
		if n > 0 || err != nil {
			return
		}
	}
	r.err = io.ErrNoProgress
}
