package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/tmc/fuzztape"
)

var noteUsers = map[string]string{
	"tok-alice": "alice",
	"tok-bob":   "bob",
}

// apiState holds one test case: a fresh server, its httptest listener, and a
// reference model of the notes each request should have left behind.
type apiState struct {
	app      *Server
	srv      *httptest.Server
	model    map[int]Note
	requests []string
}

// caller describes who sends a request. Anonymous sends no token and mallory
// sends a forged one; both must be refused with 401.
type caller struct {
	name  string
	token string
	user  string
}

var callers = []caller{
	{"alice", "tok-alice", "alice"},
	{"bob", "tok-bob", "bob"},
	{"anonymous", "", ""},
	{"mallory", "tok-forged", ""},
}

// noteBodies are candidate request bodies for POST /notes. An empty body field
// marks a request the server must reject with 400.
var noteBodies = []struct{ raw, body string }{
	{`{"body":"hi"}`, "hi"},
	{`{"body":"multi\nline ✓"}`, "multi\nline ✓"},
	{`{"body":""}`, ""},
	{`{"body":`, ""},
	{`not json`, ""},
}

func (s *apiState) do(t *fuzztape.T, method, path string, c caller, body string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, s.srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := s.srv.Client().Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("%s %s: read body: %v", method, path, err)
	}
	line := fmt.Sprintf("%s %s as %s -> %d", method, path, c.name, resp.StatusCode)
	s.requests = append(s.requests, line)
	t.Logf("%s", line)
	return resp.StatusCode, b
}

// pickID returns the ID of an existing note, or one that never existed.
func (s *apiState) pickID(t *fuzztape.T) int {
	return fuzztape.Pick(t.Tape, append(slices.Sorted(maps.Keys(s.model)), 99))
}

// wantOwned returns the status a request on note id should get from c.
func (s *apiState) wantOwned(c caller, id int, ok int) int {
	if c.user == "" {
		return http.StatusUnauthorized
	}
	if n, found := s.model[id]; !found || n.Owner != c.user {
		return http.StatusNotFound
	}
	return ok
}

func noteMachine(ownerCheck bool) fuzztape.Machine[*apiState] {
	return fuzztape.Machine[*apiState]{
		Name: "FuzzHTTPAPI",
		Init: func(t *fuzztape.T) *apiState {
			app := NewServer(noteUsers)
			app.ownerCheck = ownerCheck
			srv := httptest.NewServer(app.Handler())
			t.Cleanup(srv.Close)
			return &apiState{app: app, srv: srv, model: map[int]Note{}}
		},
		Ops: []fuzztape.Op[*apiState]{
			{Name: "create", Apply: func(t *fuzztape.T, s *apiState) {
				c := fuzztape.Pick(t.Tape, callers)
				b := fuzztape.Pick(t.Tape, noteBodies)
				code, resp := s.do(t, "POST", "/notes", c, b.raw)
				want := http.StatusCreated
				switch {
				case c.user == "":
					want = http.StatusUnauthorized
				case b.body == "":
					want = http.StatusBadRequest
				}
				if code != want {
					t.Fatalf("POST /notes %s as %s: got %d, want %d", b.raw, c.name, code, want)
				}
				if code != http.StatusCreated {
					return
				}
				var r struct{ ID int }
				if err := json.Unmarshal(resp, &r); err != nil {
					t.Fatalf("POST /notes: decode %q: %v", resp, err)
				}
				if _, dup := s.model[r.ID]; dup {
					t.Fatalf("POST /notes: reused id %d", r.ID)
				}
				s.model[r.ID] = Note{Owner: c.user, Body: b.body}
			}},
			{Name: "get", Apply: func(t *fuzztape.T, s *apiState) {
				c, id := fuzztape.Pick(t.Tape, callers), s.pickID(t)
				code, resp := s.do(t, "GET", fmt.Sprintf("/notes/%d", id), c, "")
				if want := s.wantOwned(c, id, http.StatusOK); code != want {
					t.Fatalf("GET /notes/%d as %s: got %d, want %d", id, c.name, code, want)
				}
				var r struct{ Body string }
				if code == http.StatusOK && (json.Unmarshal(resp, &r) != nil || r.Body != s.model[id].Body) {
					t.Fatalf("GET /notes/%d: got %q, want body %q", id, resp, s.model[id].Body)
				}
			}},
			{Name: "delete", Apply: func(t *fuzztape.T, s *apiState) {
				c, id := fuzztape.Pick(t.Tape, callers), s.pickID(t)
				code, _ := s.do(t, "DELETE", fmt.Sprintf("/notes/%d", id), c, "")
				if want := s.wantOwned(c, id, http.StatusNoContent); code != want {
					t.Fatalf("DELETE /notes/%d as %s: got %d, want %d", id, c.name, code, want)
				}
				if code == http.StatusNoContent {
					delete(s.model, id)
				}
			}},
			{Name: "list", Apply: func(t *fuzztape.T, s *apiState) {
				c := fuzztape.Pick(t.Tape, callers)
				code, resp := s.do(t, "GET", "/notes", c, "")
				want := http.StatusOK
				if c.user == "" {
					want = http.StatusUnauthorized
				}
				if code != want {
					t.Fatalf("GET /notes as %s: got %d, want %d", c.name, code, want)
				}
				if code != http.StatusOK {
					return
				}
				var got []int
				if err := json.Unmarshal(resp, &got); err != nil {
					t.Fatalf("GET /notes: decode %q: %v", resp, err)
				}
				wantIDs := []int{}
				for id, n := range s.model {
					if n.Owner == c.user {
						wantIDs = append(wantIDs, id)
					}
				}
				slices.Sort(wantIDs)
				if !slices.Equal(got, wantIDs) {
					t.Fatalf("GET /notes as %s: got %v, want %v", c.name, got, wantIDs)
				}
			}},
		},
		// Check looks past the HTTP responses into the store itself: every
		// stored note must match the model, with the same owner and body.
		Check: func(t *fuzztape.T, s *apiState) {
			snap := s.app.Snapshot()
			for id, n := range snap {
				if s.model[id] != n {
					t.Fatalf("store has note %d %+v, model has %+v", id, n, s.model[id])
				}
			}
			for id, n := range s.model {
				if _, ok := snap[id]; !ok {
					t.Fatalf("store lost note %d owned by %s", id, n.Owner)
				}
			}
		},
		MaxOps: 12,
	}
}

func TestHTTPAPI(t *testing.T) {
	noteMachine(true).Run(t, 300)
}

func FuzzHTTPAPI(f *testing.F) {
	noteMachine(true).Fuzz(f)
}
