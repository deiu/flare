package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// eventsServer answers GET /events with the given body, and records the
// query of the request.
func eventsServer(t *testing.T, body string, query *string) *Client {
	t.Helper()
	sock := serveDocker(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/_ping":
			fmt.Fprint(w, "OK")
		case "/events":
			if query != nil {
				*query = r.URL.RawQuery
			}
			fmt.Fprint(w, body)
		default:
			http.NotFound(w, r)
		}
	}))
	c, err := connect(context.Background(), []string{sock}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestEventsGivesOnlyTheActionsThatChangeWhatAScanReads(t *testing.T) {
	body := `{"Type":"image","Action":"pull"}
{"Type":"image","Action":"save"}
{"Type":"container","Action":"start"}
{"Type":"container","Action":"create"}
{"Type":"container","Action":"exec_start: sh"}
{"Type":"image","Action":"delete"}
{"Type":"image","Action":"create"}
{"Action":"create"}
{"Type":"image"}
{"Type":"container","Action":"destroy"}
`
	c := eventsServer(t, body, nil)
	var got []Event
	err := c.Events(context.Background(), func(e Event) error {
		got = append(got, e)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []Event{{"image", "pull"}, {"container", "create"}, {"image", "delete"}, {"image", "create"}, {"container", "destroy"}}
	if !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
}

func TestEventsSendsTheAllowList(t *testing.T) {
	var rawQuery string
	c := eventsServer(t, "", &rawQuery)
	if err := c.Events(context.Background(), func(Event) error { return nil }); err != nil {
		t.Fatal(err)
	}
	vals := parseQuery(t, rawQuery)
	var filters map[string][]string
	if err := json.Unmarshal([]byte(vals), &filters); err != nil {
		t.Fatalf("filters %q: %v", vals, err)
	}
	types := slices.Clone(filters["type"])
	slices.Sort(types)
	if !slices.Equal(types, []string{"container", "image"}) {
		t.Errorf("types = %v", types)
	}
	var allowed []string
	for _, acts := range EventActions {
		allowed = append(allowed, acts...)
	}
	got := slices.Clone(filters["event"])
	slices.Sort(got)
	slices.Sort(allowed)
	if !slices.Equal(got, allowed) {
		t.Errorf("events = %v, want the allowed actions %v", got, allowed)
	}
	for _, a := range []string{"save", "start", "die", "stop"} {
		if slices.Contains(filters["event"], a) {
			t.Errorf("the filter lets %q through", a)
		}
	}
}

func parseQuery(t *testing.T, raw string) string {
	t.Helper()
	rest, ok := strings.CutPrefix(raw, "filters=")
	if !ok {
		t.Fatalf("query %q has no filters", raw)
	}
	s, err := url.QueryUnescape(rest)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestEventsEndsAtTheEndOfTheStream(t *testing.T) {
	c := eventsServer(t, `{"Type":"image","Action":"pull"}`+"\n", nil)
	if err := c.Events(context.Background(), func(Event) error { return nil }); err != nil {
		t.Errorf("err = %v, want nil at the end of the stream", err)
	}
}

func TestEventsStopsAnObjectOverOneMebibyte(t *testing.T) {
	big := `{"Type":"image","Action":"pull","Actor":{"Attributes":{"x":"` + strings.Repeat("a", maxEventBytes+10) + `"}}}`
	c := eventsServer(t, big, nil)
	if err := c.Events(context.Background(), func(Event) error { return nil }); !errors.Is(err, errEventTooBig) {
		t.Errorf("err = %v, want errEventTooBig for an object over 1 MiB", err)
	}
}

func TestEventsReturnsTheErrorOfTheCallback(t *testing.T) {
	c := eventsServer(t, `{"Type":"image","Action":"pull"}`+"\n", nil)
	stop := fmt.Errorf("stop")
	if err := c.Events(context.Background(), func(Event) error { return stop }); err != stop {
		t.Errorf("err = %v, want the callback's error", err)
	}
}

func TestEventsEndsWithTheContextError(t *testing.T) {
	sock := serveDocker(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			fmt.Fprint(w, "OK")
			return
		}
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	c, err := connect(context.Background(), []string{sock}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	ready := false
	ctx = WithReady(ctx, func() { ready = true; cancel() })
	if err := c.Events(ctx, func(Event) error { return nil }); err != context.Canceled {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	if !ready {
		t.Error("ready must be signalled once the daemon answered 200")
	}
}

func TestEventsAnswerThatIsNotOKIsAnErrorWithNoReady(t *testing.T) {
	sock := serveDocker(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			fmt.Fprint(w, "OK")
			return
		}
		http.Error(w, "no", 500)
	}))
	c, err := connect(context.Background(), []string{sock}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithReady(context.Background(), func() { t.Error("ready after a 500") })
	if err := c.Events(ctx, func(Event) error { return nil }); err == nil {
		t.Error("a 500 must be an error")
	}
}

func TestEventsEndsWhenTheConnectionIsCutAfterAnEvent(t *testing.T) {
	// A Docker that quits may drop the connection in the middle of the
	// chunked body: the client then sees an unexpected end of file.
	sock := serveDocker(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			fmt.Fprint(w, "OK")
			return
		}
		conn, buf, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		ev := `{"Type":"image","Action":"pull"}` + "\n"
		fmt.Fprintf(buf, "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n%x\r\n%s\r\n", len(ev), ev)
		buf.Flush()
	}))
	c, err := connect(context.Background(), []string{sock}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	var got []Event
	err = c.Events(context.Background(), func(e Event) error { got = append(got, e); return nil })
	if err != nil {
		t.Errorf("err = %v, want nil for a cut stream", err)
	}
	if len(got) != 1 {
		t.Errorf("events = %v, want the one event before the cut", got)
	}
}
