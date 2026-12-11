package httpapi

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Note is a single note stored by a [Server].
type Note struct {
	Owner string
	Body  string
}

// Server is an in-memory HTTP notes service authenticated with bearer tokens.
// Users can create, list, fetch, and delete their own notes.
// The zero value is not usable; use [NewServer].
type Server struct {
	ownerCheck bool
	tokens     map[string]string

	mu    sync.Mutex
	next  int
	notes map[int]Note
}

// NewServer returns a [Server] that maps each bearer token in tokens to its
// username.
func NewServer(tokens map[string]string) *Server {
	return &Server{
		ownerCheck: true,
		tokens:     maps.Clone(tokens),
		notes:      map[int]Note{},
	}
}

// Handler returns the [http.Handler] serving the notes API:
//
//   - POST /notes
//   - GET /notes
//   - GET /notes/{id}
//   - DELETE /notes/{id}
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /notes", s.auth(s.create))
	mux.HandleFunc("GET /notes", s.auth(s.list))
	mux.HandleFunc("GET /notes/{id}", s.auth(s.get))
	mux.HandleFunc("DELETE /notes/{id}", s.auth(s.delete))
	return mux
}

// Snapshot returns a copy of all notes currently stored in the server, keyed
// by note ID.
func (s *Server) Snapshot() map[int]Note {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.notes)
}

func (s *Server) auth(h func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		user := s.tokens[tok]
		if !ok || user == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		h(w, r, user)
	}
}

func (s *Server) create(w http.ResponseWriter, r *http.Request, user string) {
	var req struct {
		Body string `json:"body"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Body == "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	s.next++
	id := s.next
	s.notes[id] = Note{Owner: user, Body: req.Body}
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]int{"id": id})
}

func (s *Server) list(w http.ResponseWriter, r *http.Request, user string) {
	s.mu.Lock()
	ids := []int{}
	for id, n := range s.notes {
		if n.Owner == user {
			ids = append(ids, id)
		}
	}
	s.mu.Unlock()
	slices.Sort(ids)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(ids)
}

func (s *Server) get(w http.ResponseWriter, r *http.Request, user string) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	s.mu.Lock()
	n, ok := s.notes[id]
	s.mu.Unlock()
	if !ok || n.Owner != user {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"body": n.Body})
}

func (s *Server) delete(w http.ResponseWriter, r *http.Request, user string) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	s.mu.Lock()
	defer s.mu.Unlock()
	n, ok := s.notes[id]
	if !ok || (s.ownerCheck && n.Owner != user) {
		http.NotFound(w, r)
		return
	}
	delete(s.notes, id)
	w.WriteHeader(http.StatusNoContent)
}
