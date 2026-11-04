package feed

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"sync"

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

// maxDecoderMemory limits the zstd window of a stream. The library clamps the
// window it accepts to this value, so a hostile frame cannot make the reader
// allocate a huge history (pipeline ruling 8). Our own shards are far smaller.
const maxDecoderMemory = 64 << 20

// ReadEntries decodes a zstd JSON-lines stream and calls fn for each entry.
func ReadEntries(r io.Reader, fn func(Entry) error) error {
	// One decoder goroutine keeps memory and CPU low on the owner's Mac.
	zr, err := zstd.NewReader(r,
		zstd.WithDecoderMaxMemory(maxDecoderMemory),
		zstd.WithDecoderConcurrency(1))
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

// blobCodec holds one encoder and one decoder for whole blobs. A sync writes
// many thousands of records, and a new zstd encoder per record would allocate
// its state each time. EncodeAll and DecodeAll are safe for concurrent use,
// and one goroutine each keeps memory low, as in ReadEntries.
var blobCodec = sync.OnceValues(func() (*zstd.Encoder, *zstd.Decoder) {
	enc, err := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedDefault), zstd.WithEncoderConcurrency(1))
	if err != nil {
		panic(err) // only a bad option fails, and the options are constants
	}
	dec, err := zstd.NewReader(nil,
		zstd.WithDecoderMaxMemory(maxDecoderMemory),
		zstd.WithDecoderConcurrency(1))
	if err != nil {
		panic(err)
	}
	return enc, dec
})

// CompressBlob returns b compressed as one zstd frame. The engine database
// stores each record this way, because plain JSON took 390 MB.
func CompressBlob(b []byte) []byte {
	enc, _ := blobCodec()
	return enc.EncodeAll(b, nil)
}

// DecompressBlob reverses CompressBlob. It shares the memory limit of
// ReadEntries, so a damaged or hostile blob cannot allocate a huge buffer.
func DecompressBlob(b []byte) ([]byte, error) {
	_, dec := blobCodec()
	return dec.DecodeAll(b, nil)
}
