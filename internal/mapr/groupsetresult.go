package mapr

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/mimecast/dtail/internal/io/pool"
	"github.com/mimecast/dtail/internal/protocol"
)

// Result returns a nicely formatted result of the query from the group set.
func (g *GroupSet) Result(query *Query, rowsLimit int, renderer ResultRenderer) (string, int, error) {
	rows, columnWidths, err := g.result(query, true)
	if err != nil {
		return "", 0, err
	}
	if query.Limit != -1 {
		rowsLimit = query.Limit
	}
	lastColumn := len(query.Select) - 1

	sb := pool.BuilderBuffer.Get().(*strings.Builder)
	defer pool.RecycleBuilderBuffer(sb)

	if renderer == nil {
		renderer = PlainResultRenderer()
	}

	g.resultWriteFormattedHeader(query, renderer, sb, lastColumn, columnWidths)
	g.resultWriteFormattedHeaderRowSeparator(query, renderer, sb, lastColumn, columnWidths)
	g.resultWriteFormattedData(renderer, sb, lastColumn, rowsLimit, columnWidths, rows)

	return sb.String(), len(rows), nil
}

// Write a nicely formatted header for the result data.
func (g *GroupSet) resultWriteFormattedHeader(query *Query, renderer ResultRenderer, sb *strings.Builder,
	lastColumn int, columnWidths []int) {

	for i, sc := range query.Select {
		format := fmt.Sprintf(" %%%ds ", columnWidths[i])
		str := fmt.Sprintf(format, sc.FieldStorage)

		g.resultWriteFormattedHeaderEntry(query, renderer, sb, sc, str)
		if i == lastColumn {
			continue
		}
		g.resultWriteFormattedHeaderEntrySeparator(renderer, sb)

	}
	sb.WriteString("\n")
}

func (g *GroupSet) resultWriteFormattedHeaderEntry(query *Query, renderer ResultRenderer, sb *strings.Builder,
	sc selectCondition, str string) {

	isGroupKey := false
	for _, groupBy := range query.GroupBy {
		if sc.FieldStorage == groupBy {
			isGroupKey = true
			break
		}
	}
	renderer.WriteHeaderEntry(sb, str, sc.FieldStorage == query.OrderBy, isGroupKey)
}

func (g *GroupSet) resultWriteFormattedHeaderEntrySeparator(renderer ResultRenderer, sb *strings.Builder) {
	renderer.WriteHeaderDelimiter(sb, protocol.FieldSeparator())
}

// This writes a nicely formatted line separating the header and the data.
func (g *GroupSet) resultWriteFormattedHeaderRowSeparator(query *Query, renderer ResultRenderer, sb *strings.Builder,
	lastColumn int, columnWidths []int) {

	for i := 0; i < len(query.Select); i++ {
		str := fmt.Sprintf("-%s-", strings.Repeat("-", columnWidths[i]))
		renderer.WriteHeaderDelimiter(sb, str)
		if i == lastColumn {
			continue
		}
		renderer.WriteHeaderDelimiter(sb, protocol.FieldSeparator())
	}
	sb.WriteString("\n")
}

// Write the result data nicely formatted.
func (g *GroupSet) resultWriteFormattedData(renderer ResultRenderer, sb *strings.Builder,
	lastColumn, rowsLimit int, columnWidths []int, rows []result) {

	for i, r := range rows {
		if i == rowsLimit {
			break
		}
		for j, value := range r.values {
			g.resultWriteFormattedDataEntry(renderer, sb, columnWidths, j, value)
			if j == lastColumn {
				continue
			}
			renderer.WriteDataDelimiter(sb, protocol.FieldSeparator())
		}
		sb.WriteString("\n")
	}
}

func (g *GroupSet) resultWriteFormattedDataEntry(renderer ResultRenderer, sb *strings.Builder,
	columnWidths []int, j int, value string) {

	format := fmt.Sprintf(" %%%ds ", columnWidths[j])
	str := fmt.Sprintf(format, value)
	renderer.WriteDataEntry(sb, str)
}

// stageQueryFile writes the query to the temporary file of its query file and
// returns both paths. The caller renames it once the outfile is written, so a
// failed export keeps the earlier query file with the earlier rows.
func (g *GroupSet) stageQueryFile(query *Query) (tmpQueryFile, queryFile string, err error) {
	queryFile = fmt.Sprintf("%s.query", query.Outfile.FilePath)
	tmpQueryFile = fmt.Sprintf("%s.tmp", queryFile)
	g.logger.Debug("Writing query file", queryFile)

	// Renaming over a directory fails. Find out now: after the rows were
	// appended it would be too late, and a retried job would append them again.
	if info, statErr := os.Lstat(queryFile); statErr == nil && info.IsDir() {
		return "", "", fmt.Errorf("write query file %q: is a directory", queryFile)
	}
	fd, err := os.OpenFile(tmpQueryFile, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0666)
	if err != nil {
		return "", "", fmt.Errorf("open temporary query file %q: %w", tmpQueryFile, err)
	}
	_, writeErr := fd.WriteString(query.RawQuery)
	if err := closeWrittenFile(fd, writeErr, tmpQueryFile); err != nil {
		return "", "", errors.Join(err, removeTemporaryFile(tmpQueryFile, os.Remove))
	}
	return tmpQueryFile, queryFile, nil
}

// WriteResult writes the result to an CSV outfile and the query to its query
// file. The query file is replaced only after the outfile was written.
func (g *GroupSet) WriteResult(query *Query, finalResult bool) error {
	if !query.HasOutfile() {
		return errors.New("no outfile specified")
	}
	rows, _, err := g.result(query, false)
	if err != nil {
		return err
	}
	tmpQueryFile, queryFile, err := g.stageQueryFile(query)
	if err != nil {
		return err
	}
	if err := g.writeOutfile(query, rows); err != nil {
		return errors.Join(err, removeTemporaryFile(tmpQueryFile, os.Remove))
	}
	if err := renameWrittenFile(tmpQueryFile, queryFile, os.Rename, os.Remove); err != nil {
		return fmt.Errorf("write query file %q: %w", queryFile, err)
	}
	return nil
}

// writeOutfile appends the rows to the outfile or replaces it with them.
func (g *GroupSet) writeOutfile(query *Query, rows []result) error {
	// By default, also write the CSV header. In append mode, what the file
	// already holds decides that and how the first new record starts.
	var err error
	writeHeader, unterminated := true, false
	if query.Outfile.AppendMode {
		if writeHeader, unterminated, err = g.inspectAppendOutfile(query.Outfile.FilePath); err != nil {
			return err
		}
	}

	// Before the outfile is opened, which creates it: a rejected result must
	// not leave an empty file behind.
	if err = validateCSVResult(query, rows, writeHeader); err != nil {
		return fmt.Errorf("write outfile %q: %w", query.Outfile.FilePath, err)
	}
	fd, err := g.getOutfileFD(query)
	if err != nil {
		return err
	}

	writeErr := g.resultWriteUnformatted(query, rows, &recordWriter{w: fd, unterminated: unterminated}, writeHeader)
	if query.Outfile.AppendMode {
		return closeWrittenFile(fd, writeErr, query.Outfile.FilePath)
	}

	tmpOutfile := fmt.Sprintf("%s.tmp", query.Outfile.FilePath)
	g.logger.Debug("Renaming outfile", tmpOutfile, "to", query.Outfile.FilePath)
	if err := closeAndRenameWrittenFile(fd, writeErr, tmpOutfile, query.Outfile.FilePath, os.Rename, os.Remove); err != nil {
		return fmt.Errorf("commit outfile %q: %w", query.Outfile.FilePath, err)
	}
	g.logger.Info("Successfully renamed outfile to", query.Outfile.FilePath)
	return nil
}

// inspectAppendOutfile reports how to append to the outfile at path: with a CSV
// header only when it doesn't exist yet or is empty, and after ending its last
// record when that lacks the final newline (unterminated). A file that may be
// written but not read cannot be checked; it is appended to as it is, with a
// warning, because failing here would lose the result.
func (g *GroupSet) inspectAppendOutfile(path string) (writeHeader, unterminated bool, err error) {
	info, statErr := os.Stat(path)
	if statErr != nil || info.Size() == 0 {
		// Opening the outfile reports a path that cannot be used.
		return true, false, nil
	}
	if !info.Mode().IsRegular() {
		return false, false, nil
	}
	fd, err := os.Open(path)
	if errors.Is(err, os.ErrPermission) {
		g.logger.Warn("Unable to check whether the outfile ends in a newline, appending anyway", path, err)
		return false, false, nil
	}
	if err != nil {
		return false, false, fmt.Errorf("check end of outfile: %w", err)
	}
	last := make([]byte, 1)
	_, readErr := fd.ReadAt(last, info.Size()-1)
	if err := errors.Join(readErr, fd.Close()); err != nil {
		return false, false, fmt.Errorf("check end of outfile %q: %w", path, err)
	}
	return false, last[0] != '\n', nil
}

// recordWriter writes CSV records to an outfile. When the last record already
// in the file is unterminated, the first write ends it, so that the first new
// record does not continue it. A result without rows writes nothing and
// therefore leaves the file as it was.
type recordWriter struct {
	w            io.Writer
	unterminated bool
}

func (r *recordWriter) Write(data []byte) (int, error) {
	if r.unterminated {
		if _, err := io.WriteString(r.w, "\n"); err != nil {
			return 0, err
		}
		r.unterminated = false
	}
	return r.w.Write(data)
}

func (g *GroupSet) getOutfileFD(query *Query) (*os.File, error) {
	if !query.Outfile.AppendMode {
		g.logger.Info("Writing to outfile", query.Outfile.FilePath)
		tmpOutfile := fmt.Sprintf("%s.tmp", query.Outfile.FilePath)
		return os.OpenFile(tmpOutfile, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0666)
	}

	g.logger.Info("Appending to outfile", query.Outfile.FilePath)
	return os.OpenFile(query.Outfile.FilePath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0666)
}

// csvHeader returns the names of the selected fields.
func csvHeader(query *Query) []string {
	header := make([]string, len(query.Select))
	for i, sc := range query.Select {
		header[i] = sc.FieldStorage
	}
	return header
}

// limitedRows returns the rows the query's limit clause leaves.
func limitedRows(query *Query, rows []result) []result {
	if query.Limit >= 0 && query.Limit < len(rows) {
		return rows[:query.Limit]
	}
	return rows
}

// validateCSVResult rejects a result with a value that contains a newline: the
// input pipeline reads physical lines, not multiline CSV records. The entire
// result is checked before anything is written, so append mode cannot leave a
// partial result behind when a later row contains one.
func validateCSVResult(query *Query, rows []result, writeHeader bool) error {
	if writeHeader {
		if err := validateCSVRecord(csvHeader(query)); err != nil {
			return fmt.Errorf("CSV header: %w", err)
		}
	}
	for i, row := range limitedRows(query, rows) {
		if err := validateCSVRecord(row.values); err != nil {
			return fmt.Errorf("CSV row %d: %w", i+1, err)
		}
	}
	return nil
}

// resultWriteUnformatted writes the rows as CSV to fd. The caller has checked
// them with validateCSVResult.
func (g *GroupSet) resultWriteUnformatted(query *Query, rows []result, fd io.Writer, writeHeader bool) error {
	w := csv.NewWriter(fd)
	w.Comma = rune(protocol.CSVDelimiter[0])
	if writeHeader {
		if err := writeCSVRecord(w, fd, csvHeader(query)); err != nil {
			return err
		}
	}
	for _, row := range limitedRows(query, rows) {
		if err := writeCSVRecord(w, fd, row.values); err != nil {
			return err
		}
	}
	w.Flush()
	return w.Error()
}

func validateCSVRecord(fields []string) error {
	for i, field := range fields {
		if strings.ContainsAny(field, "\r\n") {
			return fmt.Errorf("column %d contains a newline; multiline CSV fields are unsupported", i+1)
		}
	}
	return nil
}

func writeCSVRecord(w *csv.Writer, fd io.Writer, fields []string) error {
	// encoding/csv writes a single empty field as a blank line, which CSV
	// readers skip. Quote it explicitly to preserve that record on reread.
	if len(fields) == 1 && fields[0] == "" {
		w.Flush()
		if err := w.Error(); err != nil {
			return err
		}
		n, err := io.WriteString(fd, "\"\"\n")
		if err == nil && n != 3 {
			return io.ErrShortWrite
		}
		return err
	}
	return w.Write(fields)
}

func closeWrittenFile(fd io.Closer, writeErr error, path string) error {
	closeErr := fd.Close()
	var errs []error
	if writeErr != nil {
		errs = append(errs, fmt.Errorf("write %q: %w", path, writeErr))
	}
	if closeErr != nil {
		errs = append(errs, fmt.Errorf("close %q: %w", path, closeErr))
	}
	return errors.Join(errs...)
}

func closeAndRenameWrittenFile(fd io.Closer, writeErr error, tmpPath, finalPath string,
	rename func(string, string) error, remove func(string) error) error {

	if err := closeWrittenFile(fd, writeErr, tmpPath); err != nil {
		return errors.Join(err, removeTemporaryFile(tmpPath, remove))
	}
	return renameWrittenFile(tmpPath, finalPath, rename, remove)
}

func renameWrittenFile(tmpPath, finalPath string,
	rename func(string, string) error, remove func(string) error) error {

	if err := rename(tmpPath, finalPath); err != nil {
		return errors.Join(
			fmt.Errorf("rename %q to %q: %w", tmpPath, finalPath, err),
			removeTemporaryFile(tmpPath, remove),
		)
	}
	return nil
}

func removeTemporaryFile(path string, remove func(string) error) error {
	if err := remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove temporary file %q: %w", path, err)
	}
	return nil
}

// ResultTable is the result of a query as data, for callers that pass it on
// to a program instead of printing it (Result) or writing a file
// (WriteResult): the select fields as Columns and one value per column in
// every row, as strings formatted like the printed table's.
type ResultTable struct {
	Columns []string
	Rows    [][]string
}

// ResultTable returns the result of the query from the group set as data,
// the rows ordered as Result prints them. The query's limit clause is not
// applied, as for Result: the caller decides how many rows it passes on.
func (g *GroupSet) ResultTable(query *Query) (ResultTable, error) {
	rows, _, err := g.result(query, false)
	if err != nil {
		return ResultTable{}, err
	}
	table := ResultTable{
		Columns: make([]string, len(query.Select)),
		Rows:    make([][]string, len(rows)),
	}
	for i, sc := range query.Select {
		table.Columns[i] = sc.FieldStorage
	}
	for i, row := range rows {
		table.Rows[i] = row.values
	}
	return table, nil
}
