package apitest

import (
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/MarkRosemaker/cassette"
)

// Recordings is the file a library's calls are recorded to, from its package's directory, pkg/NAME.
const Recordings = "../../api/interactions.json"

// Recording starts a test that records a library's calls against the real API. It is the file for the client to
// record them to, with its WithDebugFile, and the HTTP client to send them with, for its WithHTTPClient.
//
// The test goes on only where it was asked for by itself, as make record does with -run '^TestRecord$': a run of
// every test, such as make ready's, skips it, so that a key in the environment is never spent on a recording nobody
// asked for. Asked for, it fails where one of the variables env names, the library's credentials, is not set.
//
// A call [Recordings] has a recording of already is answered from it, and never reaches the API, so that recording
// again, while a test is worked on, costs what is new. Which recording answers a request is cassette's to say (see
// [cassette.MatchRequest]): the same method, URL and body, a value masked in the file matching any. Four kinds of
// recording answer none, and are made anew: one whose answer says to try again or that the key was wrong (401, 403,
// 429 or a server's error), one of a request whose body was left out, since nothing tells it from another, and one
// whose body masks what the request sends, as a sign-in's does its credentials, since its answer, such as a session,
// is masked too and of no use to a call sent after it. And once a call has been sent, every call after it is sent
// too: an answer may depend on the calls before it, as a list does on what was made, and one from the file beside
// one from the API would be a sequence the API never gave. So a request that never matches its recording, as one
// whose body carries a credential, or a time or a random ID, sends every call after it on every run: make such
// calls as late in the test as it allows.
//
// The client records into a file of the test's own. Where the test passes, that file becomes [Recordings], which
// then holds the calls of this run, once each and in order, those answered from it as they were. Where it fails,
// [Recordings] keeps what it had and gains what this run recorded, so a run that stops half-way loses nothing.
// Removing [Recordings] before the run records everything anew.
func Recording(tb testing.TB, env ...string) (string, *http.Client) {
	tb.Helper()

	if !ranAlone(tb.Name()) {
		tb.Skipf("recording only when asked for by itself: go test -run '^%s$'", tb.Name())
	}

	for _, name := range env {
		if os.Getenv(name) == "" {
			tb.Fatalf("%s is not set", name)
		}
	}

	recorded, err := cassette.InteractionsReadFile(Recordings)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		tb.Fatal(err)
	}

	var kept cassette.Interactions

	for _, ia := range recorded {
		if !again(ia.Response.StatusCode) {
			kept = append(kept, ia)
		}
	}

	r := &reuse{}
	r.rec = cassette.Replay(kept, cassette.RecordMisses(r), cassette.WithMatcher(r.match))

	run := filepath.Join(tb.TempDir(), "interactions.json")

	tb.Cleanup(func() {
		answered := len(kept) - len(r.rec.Unused())
		tb.Logf("%d calls answered from the recordings, %d sent to the API", answered, len(r.rec.Interactions())-answered)

		if err := keep(run, tb.Failed()); err != nil {
			tb.Errorf("keeping the recordings: %v", err)
		}
	})

	return run, &http.Client{Transport: r.rec}
}

// keep moves what the run recorded into [Recordings]: in its place where the run passed, and beside what it has
// where it failed. A run that recorded nothing leaves it as it is.
func keep(run string, failed bool) error {
	ias, err := cassette.InteractionsReadFile(run)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}

	if !failed {
		return ias.WriteFile(Recordings)
	}

	for _, ia := range ias {
		if err := cassette.AddInteraction(Recordings, ia); err != nil {
			return err
		}
	}

	return nil
}

// reuse answers calls from recordings until one has to be sent, and sends every call from then on.
type reuse struct {
	rec  *cassette.Recorder
	live atomic.Bool
}

// RoundTrip sends a call that no recording answered.
func (r *reuse) RoundTrip(req *http.Request) (*http.Response, error) {
	r.live.Store(true)

	return http.DefaultTransport.RoundTrip(req)
}

// match matches a request to a recording as [cassette.MatchRequest] does, but to none once a call was sent, to none
// whose body was left out of the recording, since any body would match it, and to none whose body masks what the
// request sends.
func (r *reuse) match(req *http.Request, rec cassette.Request) error {
	switch {
	case r.live.Load():
		return errors.New("a call before this one was sent, so this one is too")
	case rec.BodyOmitted:
		return fmt.Errorf("the recording of %s %s leaves out its body", rec.Method, &rec.URL)
	}

	if err := cassette.MatchRequest()(req, rec); err != nil {
		return err
	}

	got, err := cassette.NewRequest(req)
	if err != nil {
		return err
	}

	if unmasks(got.Body, rec.Body) {
		return fmt.Errorf("the request sends what the recording of %s %s masks", rec.Method, &rec.URL)
	}

	return nil
}

// unmasks reports whether the JSON body got sends a value that want, its recording, masks. A masked value got sends,
// taken from an answer the file gave, is no such value.
func unmasks(got, want []byte) bool {
	var g, w any
	if json.Unmarshal(got, &g) != nil || json.Unmarshal(want, &w) != nil {
		return false
	}

	return sendsMasked(g, w)
}

// sendsMasked reports whether got holds a value that want masks, where want holds it.
func sendsMasked(got, want any) bool {
	switch w := want.(type) {
	case string:
		g, ok := got.(string)
		return ok && cassette.IsMasked(w) && !cassette.IsMasked(g)
	case map[string]any:
		g, _ := got.(map[string]any)
		for name, v := range w {
			if sendsMasked(g[name], v) {
				return true
			}
		}
	case []any:
		g, _ := got.([]any)
		for i, v := range w {
			if i < len(g) && sendsMasked(g[i], v) {
				return true
			}
		}
	}

	return false
}

// again reports whether a response with the status says nothing of the call but to make it again: later, or with
// the right key.
func again(status int) bool {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests:
		return true
	default:
		return status >= http.StatusInternalServerError
	}
}

// ranAlone reports whether go test's -run names the test, and no other.
func ranAlone(name string) bool {
	run := flag.Lookup("test.run")
	if run == nil {
		return false
	}

	pattern := strings.TrimSuffix(strings.TrimPrefix(run.Value.String(), "^"), "$")

	return strings.TrimSuffix(strings.TrimPrefix(pattern, "("), ")") == name
}
