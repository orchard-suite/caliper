package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/orchard-suite/caliper/internal/laws"
	"github.com/orchard-suite/caliper/internal/numbers"
)

const token = "orr_src_a-made-up-token"

// fake is a hub that answers as it is told to.
type fake struct {
	*httptest.Server
	calls []string
	// say answers a call in place of the hub, and false to let it pass.
	say func(w http.ResponseWriter, call string, n int) bool
}

func newFake(t *testing.T, say func(w http.ResponseWriter, call string, n int) bool) *fake {
	f := &fake{say: say}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+token {
			t.Errorf("%s came with %q", r.URL, got)
		}
		body, _ := io.ReadAll(r.Body)
		call := r.Method + " " + strings.TrimPrefix(r.URL.EscapedPath(), "/v1/ingest/")
		n := 0
		for _, c := range f.calls {
			if c == call {
				n++
			}
		}
		f.calls = append(f.calls, call)
		switch {
		case f.say != nil && f.say(w, call, n):
		case call == "POST runs":
			w.WriteHeader(http.StatusCreated)
			fmt.Fprint(w, `{"id": "run-1"}`)
		case strings.HasSuffix(call, "/commit"):
			fmt.Fprint(w, `{"counts": {"created": 1, "updated": 2, "unchanged": 3, "missing": 4}}`)
		case len(body) > 0 && !json.Valid(body):
			t.Errorf("%s holds no JSON: %s", call, body)
		default:
			fmt.Fprint(w, `{}`)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

// push sends one made-up push, and answers how long it waited between tries.
func push(t *testing.T, address string) (sent Sent, waits []time.Duration, err error) {
	t.Helper()
	c, err := New(address+"/", " "+token+"\n")
	if err != nil {
		t.Fatal(err)
	}
	c.wait = func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }
	n := numbers.Numbers{Laws: []numbers.Law{{Law: laws.Law{Name: "apart"}, Stand: numbers.Holds}}}
	sent, err = c.Send(t.Context(), Push("github/acme/shop", "c1", time.Unix(0, 0), n))
	return sent, waits, err
}

var whole = []string{"PUT blueprints", "PATCH entities/sw_repository/github%2Facme%2Fshop", "POST runs", "PUT runs/run-1/entities", "POST runs/run-1/commit"}

func TestAPushIsFiveCalls(t *testing.T) {
	f := newFake(t, nil)
	sent, waits, err := push(t, f.URL)
	if err != nil || !slices.Equal(f.calls, whole) || len(waits) > 0 {
		t.Errorf("a push is %v, waits %v, and ends in %v", f.calls, waits, err)
	}
	if want := (Sent{1, 2, 3, 4}); sent != want {
		t.Errorf("sent = %+v, want %+v", sent, want)
	}
}

func TestABusyHubIsAskedAgain(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, call string, n int) bool {
		switch {
		case call == whole[0] && n == 0:
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusTooManyRequests)
		case call == whole[1] && n < 2:
			w.WriteHeader(http.StatusBadGateway)
		case call == whole[2] && n == 0:
			panic(http.ErrAbortHandler) // The connection drops.
		default:
			return false
		}
		return true
	})
	_, waits, err := push(t, f.URL)
	if want := []time.Duration{7 * time.Second, time.Second, 2 * time.Second, time.Second}; err != nil || !slices.Equal(waits, want) {
		t.Errorf("it waits %v, want %v, and ends in %v", waits, want, err)
	}
}

func TestAHubThatStaysDownIsAnError(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, call string, _ int) bool {
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprintf(w, `{"error": "no room for %s"}`, token)
		return true
	})
	_, waits, err := push(t, f.URL)
	if err == nil || len(f.calls) != tries || len(waits) != tries-1 {
		t.Fatalf("it asks %d times and ends in %v", len(f.calls), err)
	}
	for _, want := range []string{"503", "no room for [the token]", "tried 4 times"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error does not say %q: %v", want, err)
		}
	}
}

func TestAHubThatAsksForTooLongAWaitIsAnError(t *testing.T) {
	f := newFake(t, func(w http.ResponseWriter, _ string, _ int) bool {
		w.Header().Set("Retry-After", time.Now().Add(time.Hour).UTC().Format(http.TimeFormat))
		w.WriteHeader(http.StatusTooManyRequests)
		return true
	})
	if _, waits, err := push(t, f.URL); err == nil || len(waits) > 0 || !strings.Contains(err.Error(), "longer than a push may take") {
		t.Errorf("it waits %v and ends in %v", waits, err)
	}
}

// What a hub refuses is named, sent once, and never half a snapshot.
func TestWhatTheHubRefusesIsNamed(t *testing.T) {
	for _, c := range []struct {
		at     string
		status int
		answer string
		calls  int
		fails  bool
		want   []string
	}{
		{whole[0], 207, `{"rejected": [{"blueprint": "caliper_law", "reason": "this source may not write it"}]}`, 1, false,
			[]string{"refused the fields (207", "caliper_law: this source may not write it"}},
		{whole[1], 422, `{"error": "rejected", "errors": [{"blueprint": "sw_repository", "key": "github/acme/shop", "reason": "entity does not exist"}]}`, 2, false,
			[]string{"refused the numbers of github/acme/shop (422", "sw_repository github/acme/shop: entity does not exist"}},
		{whole[1], 401, `{"error": "no such token"}`, 2, false, []string{"401", "no such token"}},
		{whole[3], 207, `{"rejected": [{"blueprint": "caliper_law", "key": "k", "field": "parts", "reason": "expected an array"}]}`, 5, true,
			[]string{"refused the laws (207", "caliper_law k, field parts: expected an array"}},
		{whole[0], 302, ``, 1, false, []string{"not the address its machines push to"}},
		{whole[0], 200, `<html>sign in</html>`, 1, false, []string{"is no hub"}},
	} {
		f := newFake(t, func(w http.ResponseWriter, call string, _ int) bool {
			if call != c.at {
				return false
			}
			w.Header().Set("Location", "/sign-in")
			w.WriteHeader(c.status)
			fmt.Fprint(w, c.answer)
			return true
		})
		_, waits, err := push(t, f.URL)
		if err == nil || len(waits) > 0 || len(f.calls) != c.calls {
			t.Errorf("%d: the calls are %v, and it ends in %v", c.status, f.calls, err)
			continue
		}
		if failed := slices.Contains(f.calls, "POST runs/run-1/fail"); failed != c.fails {
			t.Errorf("%d: the run is failed: %v, want %v", c.status, failed, c.fails)
		}
		for _, want := range c.want {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%d: the error does not say %q: %v", c.status, want, err)
			}
		}
	}
}

func TestAnAddressThatIsNoneIsRefused(t *testing.T) {
	for _, address := range []string{"orrery.example.com", "ftp://orrery.example.com", "https://", "https://user:a-word@orrery.example.com", "https://orrery.example.com/?a=b"} {
		if _, err := New(address, token); err == nil || strings.Contains(err.Error(), "a-word") {
			t.Errorf("%s is taken, or told: %v", address, err)
		}
	}
}

// The owner sets a budget, and the hub works out what it derives. A push
// writes neither, and every field it writes is one it offers.
func TestAPushWritesOnlyItsOwnFields(t *testing.T) {
	offered := map[string]map[string]Field{}
	for _, b := range blueprints() {
		offered[b.ID] = b.Fields
	}
	no := func(f Field) bool { return f.Overridable != nil && !*f.Overridable }
	n := numbers.Numbers{Laws: []numbers.Law{{}}}
	for kind, fields := range map[string]map[string]any{repositoryKind: repository("c1", n), lawKind: lawsOf("k", "c1", n.Laws)[0].Fields} {
		for name := range fields {
			if f, held := offered[kind][name]; !held || !no(f) || f.Calculation != "" || f.Light != "" {
				t.Errorf("a push writes %s of %s, which is offered as %+v", name, kind, f)
			}
		}
		for name, f := range offered[kind] {
			if _, sent := fields[name]; no(f) != sent {
				t.Errorf("%s of %s is Caliper's own: %v, and sent: %v", name, kind, no(f), sent)
			}
		}
	}
	for _, name := range []string{changeSpread, oldBreaks, hiddenTies} {
		of := offered[repositoryKind]
		if n := of[name]; n.Calculation != name+"_read" || n.History.Keep != "730d" || n.Budget.Max.Field != name+"_budget" {
			t.Errorf("%s is offered as %+v", name, n)
		}
		if of[name+"_budget"].Type != "number" || of[name+"_light"].Light != name || of[name+"_trend"].History.Of != name {
			t.Errorf("what reads %s is offered as %+v", name, of)
		}
	}
}
