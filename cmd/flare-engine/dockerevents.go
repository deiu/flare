package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/deiu/flare/internal/engine"
	"github.com/deiu/flare/internal/inventory/docker"
)

// exitDockerOff: `docker-events` found no Docker that answers. It is not a
// failure: the app waits and tries again later (R597).
const exitDockerOff = 9

const dockerEventsUsage = `usage: flare-engine docker-events

Follows the Docker event stream over the local socket. It prints
{"type":"ready"} once the stream is open, then one line {"type":...,"action":...}
for each image or container event that changes what a scan reads. It ends at
end of file on standard input. Exit code 0: the stream ended, the input
ended or SIGTERM came.
9: Docker does not answer. 1: another error.`

// eventSource is the Docker event stream; the tests give a fake one.
type eventSource interface {
	Events(ctx context.Context, fn func(docker.Event) error) error
}

// dockerConnect finds the Docker socket (docker.Connect: the local socket
// only, only when Docker already runs).
var dockerConnect = func(ctx context.Context, home string) (eventSource, error) {
	c, err := docker.Connect(ctx, home)
	if err != nil {
		return nil, err
	}
	return c, nil
}

// commandStdin is what the command watches for end of file; a test replaces
// it.
var commandStdin io.Reader = os.Stdin

// dockerEventsCmd runs `flare-engine docker-events` (R589). It is a long
// lived command for the app, so that the app speaks no HTTP and the socket
// rules stay in docker.Connect. It takes no lock and opens no database. A
// line holds the type and the action and nothing else: no name, tag or ID.
// It ends when the stream ends, on end of file of standard input (the app
// quit or crashed) and on SIGTERM.
func dockerEventsCmd(args []string, stdout, stderr io.Writer) int {
	set := flag.NewFlagSet("docker-events", flag.ContinueOnError)
	set.SetOutput(stderr)
	set.Usage = func() { fmt.Fprintln(stderr, dockerEventsUsage) }
	if err := set.Parse(args); errors.Is(err, flag.ErrHelp) {
		return exitOK
	} else if err != nil {
		return exitUsage
	}
	if set.NArg() > 0 {
		fmt.Fprintf(stderr, "flare-engine docker-events: unexpected arguments %v\n", set.Args())
		return exitUsage
	}
	opts := engine.ApplyResourceLimits(func() engine.Options {
		o := engine.DefaultOptions()
		o.Background = true
		return o
	}())

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	// The app owns the other end of standard input: when it quits or
	// crashes the pipe closes, and nothing keeps the stream alive.
	in := commandStdin
	go func() {
		io.Copy(io.Discard, in)
		cancel()
	}()

	src, err := dockerConnect(ctx, opts.Home)
	if err != nil {
		// A cancel during the connect (end of file on standard input, or
		// SIGTERM) makes the ping fail, and docker.Connect calls that "not
		// running". Exit 9 means only that Docker is off (R597), so the
		// cancel is checked first.
		if ctx.Err() != nil {
			return exitOK
		}
		if errors.Is(err, docker.ErrNotRunning) {
			return exitDockerOff
		}
		fmt.Fprintf(stderr, "flare-engine docker-events: %v\n", err)
		return exitFatal
	}
	enc := json.NewEncoder(stdout)
	ctx = docker.WithReady(ctx, func() { enc.Encode(map[string]string{"type": "ready"}) })
	err = src.Events(ctx, func(e docker.Event) error {
		return enc.Encode(struct {
			Type   string `json:"type"`
			Action string `json:"action"`
		}{e.Type, e.Action})
	})
	if err != nil && ctx.Err() == nil {
		fmt.Fprintf(stderr, "flare-engine docker-events: %v\n", err)
		return exitFatal
	}
	return exitOK
}
