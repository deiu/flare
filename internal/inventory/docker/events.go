package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"
)

// Event is one Docker event, reduced to what the app needs to know: that an
// image or a container changed. It holds no name, tag or ID, so nothing of
// the inventory leaves the engine with it (R589).
type Event struct{ Type, Action string }

// EventActions is the allow list of the events that change what a scan reads
// (R589). The image actions include `create`, which the containerd image
// store of Docker Desktop gives for a pull: more scans, never fewer. `save`
// is missing on purpose: the image export of a scan gives it, and a scan
// must never start the next one. Container start and stop are missing too
// (spec 2); the daily scan covers the exposure.
var EventActions = map[string][]string{
	"image":     {"pull", "tag", "untag", "delete", "load", "import", "create"},
	"container": {"create", "destroy"},
}

// maxEventBytes is the largest event object that Events reads. A daemon
// that sends more is broken, and the stream ends with an error.
const maxEventBytes = 1 << 20

type readyKey struct{}

// WithReady returns a context whose Events call runs fn once the daemon has
// answered GET /events with 200, so that a caller can tell "the stream is
// open" from "the connection is still being made" with no event yet.
func WithReady(ctx context.Context, fn func()) context.Context {
	return context.WithValue(ctx, readyKey{}, fn)
}

// SignalReady runs the function that WithReady put in ctx, if any. Events
// calls it; a fake event source of a test calls it too.
func SignalReady(ctx context.Context) {
	if fn, ok := ctx.Value(readyKey{}).(func()); ok && fn != nil {
		fn()
	}
}

// Events follows the daemon's event stream (GET /events) and calls fn for
// each event of EventActions, in order. The request carries that list as a
// filter and the answer is checked again, so a daemon that ignores the
// filter still gives nothing else. An event with no Type or no Action is
// dropped. The call has no timeout: it returns nil when the stream ends
// (Docker quit), ctx.Err() when ctx ends, and any other error otherwise,
// among them an object over 1 MiB or the error of fn.
func (c *Client) Events(ctx context.Context, fn func(Event) error) error {
	filters := map[string][]string{}
	// The list has `create` twice, once for each type; the daemon takes it.
	for _, typ := range []string{"image", "container"} {
		filters["type"] = append(filters["type"], typ)
		filters["event"] = append(filters["event"], EventActions[typ]...)
	}
	raw, err := json.Marshal(filters)
	if err != nil {
		return err
	}
	resp, err := c.get(ctx, "/events?filters="+url.QueryEscape(string(raw)))
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	defer resp.Body.Close()
	SignalReady(ctx)

	lr := &eventReader{r: resp.Body}
	dec := json.NewDecoder(lr)
	lr.dec = dec
	for {
		var raw struct{ Type, Action string }
		if err := dec.Decode(&raw); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			// Docker that quits may cut the chunked body instead of
			// ending it: that is the end of the stream too.
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return nil
			}
			return fmt.Errorf("GET /events: %w", err)
		}
		if !slices.Contains(EventActions[raw.Type], raw.Action) {
			continue
		}
		if err := fn(Event{Type: raw.Type, Action: raw.Action}); err != nil {
			return err
		}
	}
}

var errEventTooBig = errors.New("an event is over 1 MiB")

// eventReader fails when more than maxEventBytes of the stream have been
// read and not yet decoded into an object. The decoder reads ahead only a
// small chunk, so the count is exact enough for a limit against a broken
// daemon.
type eventReader struct {
	r    io.Reader
	dec  *json.Decoder
	read int64
}

func (e *eventReader) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	e.read += int64(n)
	// The offset moves only when an object is whole, so the difference is
	// what the object in progress has used. The check follows the read, so
	// the read that would finish an oversized object fails too.
	if e.read-e.dec.InputOffset() > maxEventBytes {
		return 0, errEventTooBig
	}
	return n, err
}
