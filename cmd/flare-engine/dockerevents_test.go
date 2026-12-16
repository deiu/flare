package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/inventory/docker"
)

// fakeEvents is an eventSource. It signals ready like the real one (once
// the daemon answered 200), then gives its events, then returns err; with
// hold it waits for its context instead.
type fakeEvents struct {
	notReady bool
	events   []docker.Event
	hold     bool
	err      error
}

func (f fakeEvents) Events(ctx context.Context, fn func(docker.Event) error) error {
	if f.notReady {
		return f.err
	}
	docker.SignalReady(ctx)
	for _, e := range f.events {
		if err := fn(e); err != nil {
			return err
		}
	}
	if f.hold {
		<-ctx.Done()
		return ctx.Err()
	}
	return f.err
}

func TestDockerEventsExitCodes(t *testing.T) {
	tests := []struct {
		name    string
		connect func(context.Context, string) (eventSource, error)
		stdin   func(t *testing.T) (io.Reader, func())
		code    int
		lines   []map[string]string
	}{
		{
			name: "Docker not running is 9 and prints nothing",
			connect: func(context.Context, string) (eventSource, error) {
				return nil, fmt.Errorf("x: %w", docker.ErrNotRunning)
			},
			code: exitDockerOff,
		},
		{
			name: "Docker not installed is 9 too",
			connect: func(context.Context, string) (eventSource, error) {
				return nil, docker.ErrNotInstalled
			},
			code: exitDockerOff,
		},
		{
			name: "end of file on standard input during the connect is 0, not 9",
			connect: func(ctx context.Context, _ string) (eventSource, error) {
				<-ctx.Done()
				return nil, fmt.Errorf("ping: %w", docker.ErrNotRunning)
			},
			stdin: func(t *testing.T) (io.Reader, func()) { return strings.NewReader(""), func() {} },
			code:  exitOK,
		},
		{
			name:    "another connect error is 1",
			connect: func(context.Context, string) (eventSource, error) { return nil, errors.New("boom") },
			code:    exitFatal,
		},
		{
			name: "an /events answer that is not 200 is 1 and prints no ready line",
			connect: func(context.Context, string) (eventSource, error) {
				return fakeEvents{notReady: true, err: errors.New("GET /events: status 500")}, nil
			},
			code: exitFatal,
		},
		{
			name: "the end of the stream is 0",
			connect: func(context.Context, string) (eventSource, error) {
				return fakeEvents{events: []docker.Event{{Type: "image", Action: "pull"}, {Type: "container", Action: "destroy"}}}, nil
			},
			code: exitOK,
			lines: []map[string]string{
				{"type": "ready"},
				{"type": "image", "action": "pull"},
				{"type": "container", "action": "destroy"},
			},
		},
		{
			name: "end of file on standard input is 0 while the stream is open",
			connect: func(context.Context, string) (eventSource, error) {
				return fakeEvents{hold: true}, nil
			},
			stdin: func(t *testing.T) (io.Reader, func()) {
				pr, pw := io.Pipe()
				return pr, func() { pw.Close() }
			},
			code:  exitOK,
			lines: []map[string]string{{"type": "ready"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			oldConnect, oldStdin := dockerConnect, commandStdin
			t.Cleanup(func() { dockerConnect, commandStdin = oldConnect, oldStdin })
			dockerConnect = tt.connect
			// A reader that never ends keeps the stdin watcher quiet in
			// the rows that end by themselves.
			closeStdin := func() {}
			pr, pw := io.Pipe()
			commandStdin = pr
			t.Cleanup(func() { pw.Close() })
			if tt.stdin != nil {
				commandStdin, closeStdin = tt.stdin(t)
			}
			var stdout, stderr bytes.Buffer
			out := &signalWriter{w: &stdout, onLine: func(n int) {
				// The stdin row closes the pipe once the ready line is out.
				if n == 1 {
					closeStdin()
				}
			}}
			// A command that does not end fails the row in 30 seconds, not
			// at the timeout of the whole test run.
			done := make(chan int, 1)
			go func() { done <- dockerEventsCmd(nil, out, &stderr) }()
			var code int
			select {
			case code = <-done:
			case <-time.After(30 * time.Second):
				t.Fatal("the command did not end")
			}
			if code != tt.code {
				t.Fatalf("exit code = %d, want %d (stderr %q)", code, tt.code, stderr.String())
			}
			var got []map[string]string
			sc := bufio.NewScanner(&stdout)
			for sc.Scan() {
				var m map[string]string
				if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
					t.Fatalf("line %q is not JSON: %v", sc.Text(), err)
				}
				got = append(got, m)
			}
			if fmt.Sprint(got) != fmt.Sprint(tt.lines) {
				t.Errorf("lines = %v, want %v", got, tt.lines)
			}
		})
	}
}

// signalWriter counts the newlines written and calls onLine with the count.
type signalWriter struct {
	w      io.Writer
	n      int
	onLine func(int)
}

func (s *signalWriter) Write(p []byte) (int, error) {
	n, err := s.w.Write(p)
	for _, b := range p[:n] {
		if b == '\n' {
			s.n++
			s.onLine(s.n)
		}
	}
	return n, err
}
