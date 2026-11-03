package feed

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"

	"github.com/klauspost/compress/zstd"
)

// Writer writes entries as zstd-compressed JSON lines.
type Writer struct {
	zw  *zstd.Encoder
	enc *json.Encoder
}

// NewWriter returns a Writer that compresses to w. Call Close to finish the stream.
func NewWriter(w io.Writer) (*Writer, error) {
	zw, err := zstd.NewWriter(w)
	if err != nil {
		return nil, err
	}
	return &Writer{zw: zw, enc: json.NewEncoder(zw)}, nil
}

// Write appends one entry.
func (w *Writer) Write(e Entry) error { return w.enc.Encode(e) }

// Close flushes and ends the zstd stream. It does not close the underlying writer.
func (w *Writer) Close() error { return w.zw.Close() }

// ReadEntries decodes a zstd JSON-lines stream and calls fn for each entry.
func ReadEntries(r io.Reader, fn func(Entry) error) error {
	zr, err := zstd.NewReader(r)
	if err != nil {
		return err
	}
	defer zr.Close()
	br := bufio.NewReader(zr)
	dec := json.NewDecoder(br)
	for {
		var e Entry
		if err := dec.Decode(&e); err == io.EOF {
			return nil
		} else if err != nil {
			return fmt.Errorf("decode entry: %w", err)
		}
		if err := fn(e); err != nil {
			return err
		}
	}
}
