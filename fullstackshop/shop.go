package fullstackshop

import (
	"embed"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
)

//go:embed index.html app.js
var webFS embed.FS

// Options configures optional planted bugs for canary and coverage-guided
// browser/backend fuzzing examples. The zero value has no planted bugs.
type Options struct {
	// BugDeepUI triggers a frontend JS error and negative total only along
	// the 4-step UI path: add item -> shipping -> express -> promo "VIP50" -> confirm.
	BugDeepUI bool

	// BugBackendDoubleCharge allows duplicate POST /api/checkout submissions
	// with the same order token to record duplicate orders silently.
	BugBackendDoubleCharge bool

	// BugCDiscountOverflow allows promo codes starting with "STACK" on
	// subtotals >= 10000 cents to return a discount exceeding the subtotal.
	BugCDiscountOverflow bool
}

// Order records one completed checkout order.
type Order struct {
	Token         string `json:"token"`
	Items         int    `json:"items"`
	SubtotalCents int    `json:"subtotal_cents"`
	DiscountCents int    `json:"discount_cents"`
	TotalCents    int    `json:"total_cents"`
}

// State is the JSON-visible checkout state returned by GET /api/state and
// mirrored in the frontend's window.__shopState.
type State struct {
	Step          string  `json:"step"` // browse, shipping, promo, review, confirmed
	Shipping      string  `json:"shipping"`
	Promo         string  `json:"promo"`
	Items         int     `json:"items"`
	SubtotalCents int     `json:"subtotal_cents"`
	DiscountCents int     `json:"discount_cents"`
	TotalCents    int     `json:"total_cents"`
	Orders        []Order `json:"orders"`
	BugDeepUI     bool    `json:"bug_deep_ui"`
}

// Server is an in-memory checkout service with an embedded JS frontend and
// JSON API.
type Server struct {
	opts Options

	mu     sync.Mutex
	state  State
	tokens map[string]bool
}

// NewServer constructs a Server in the initial "browse" state.
func NewServer(opts Options) *Server {
	return &Server{
		opts: opts,
		state: State{
			Step:      "browse",
			Shipping:  "standard",
			BugDeepUI: opts.BugDeepUI,
		},
		tokens: make(map[string]bool),
	}
}

// EvalPromo computes the discount in cents for a promo code and subtotal.
// When bugOverflow is true, codes starting with "STACK" on subtotals >= 10000
// return a discount larger than subtotal (mirroring c/promo.c).
func EvalPromo(subtotalCents int, code string, bugOverflow bool) int {
	if subtotalCents <= 0 {
		return 0
	}
	code = strings.ToUpper(strings.TrimSpace(code))
	switch {
	case code == "SAVE10":
		return subtotalCents / 10
	case code == "VIP50":
		d := subtotalCents / 2
		if d > 5000 {
			return 5000
		}
		return d
	case strings.HasPrefix(code, "STACK"):
		if bugOverflow && subtotalCents >= 10000 {
			// Planted bug: stacked multiplier exceeds subtotal.
			return subtotalCents + 500
		}
		d := subtotalCents / 4
		if d > 3000 {
			return 3000
		}
		return d
	default:
		return 0
	}
}

// Snapshot returns a copy of the current server state for model checks.
func (s *Server) Snapshot() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := s.state
	if len(s.state.Orders) > 0 {
		cp.Orders = make([]Order, len(s.state.Orders))
		copy(cp.Orders, s.state.Orders)
	}
	return cp
}

// Handler returns the http.Handler serving the embedded frontend and JSON API.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		b, _ := webFS.ReadFile("index.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(b)
	})
	mux.HandleFunc("GET /app.js", func(w http.ResponseWriter, r *http.Request) {
		b, _ := webFS.ReadFile("app.js")
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		_, _ = w.Write(b)
	})
	mux.HandleFunc("GET /api/state", s.handleState)
	mux.HandleFunc("POST /api/cart/add", s.handleAdd)
	mux.HandleFunc("POST /api/step", s.handleStep)
	mux.HandleFunc("POST /api/shipping", s.handleShipping)
	mux.HandleFunc("POST /api/promo", s.handlePromo)
	mux.HandleFunc("POST /api/checkout", s.handleCheckout)
	mux.HandleFunc("POST /api/reset", s.handleReset)
	return mux
}

func (s *Server) recomputeLocked() {
	shipCents := 0
	if s.state.Items > 0 && s.state.Shipping == "express" {
		shipCents = 1500
	}
	s.state.DiscountCents = EvalPromo(s.state.SubtotalCents, s.state.Promo, s.opts.BugCDiscountOverflow)
	s.state.TotalCents = s.state.SubtotalCents + shipCents - s.state.DiscountCents
}

func (s *Server) writeState(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(s.Snapshot())
}

func (s *Server) handleState(w http.ResponseWriter, _ *http.Request) {
	s.writeState(w)
}

func (s *Server) handleAdd(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PriceCents int `json:"price_cents"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.PriceCents <= 0 || req.PriceCents > 20000 {
		http.Error(w, "invalid price", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	s.state.Items++
	s.state.SubtotalCents += req.PriceCents
	s.recomputeLocked()
	s.mu.Unlock()
	s.writeState(w)
}

func (s *Server) handleStep(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Step string `json:"step"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	switch req.Step {
	case "browse", "shipping", "promo", "review":
		if req.Step != "browse" && s.state.Items == 0 {
			s.mu.Unlock()
			http.Error(w, "cart empty", http.StatusConflict)
			return
		}
		s.state.Step = req.Step
	default:
		s.mu.Unlock()
		http.Error(w, "unknown step", http.StatusBadRequest)
		return
	}
	s.mu.Unlock()
	s.writeState(w)
}

func (s *Server) handleShipping(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Method string `json:"method"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || (req.Method != "standard" && req.Method != "express") {
		http.Error(w, "invalid shipping", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	s.state.Shipping = req.Method
	s.recomputeLocked()
	s.mu.Unlock()
	s.writeState(w)
}

func (s *Server) handlePromo(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	s.state.Promo = strings.ToUpper(strings.TrimSpace(req.Code))
	s.recomputeLocked()
	s.mu.Unlock()
	s.writeState(w)
}

func (s *Server) handleCheckout(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Token) == "" {
		http.Error(w, "missing token", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	if s.state.Items == 0 {
		s.mu.Unlock()
		http.Error(w, "cart empty", http.StatusConflict)
		return
	}
	if !s.opts.BugBackendDoubleCharge && s.tokens[req.Token] {
		s.mu.Unlock()
		s.writeState(w)
		return
	}
	s.tokens[req.Token] = true
	s.state.Orders = append(s.state.Orders, Order{
		Token:         req.Token,
		Items:         s.state.Items,
		SubtotalCents: s.state.SubtotalCents,
		DiscountCents: s.state.DiscountCents,
		TotalCents:    s.state.TotalCents,
	})
	s.state.Step = "confirmed"
	s.mu.Unlock()
	s.writeState(w)
}

func (s *Server) handleReset(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	s.state = State{
		Step:      "browse",
		Shipping:  "standard",
		BugDeepUI: s.opts.BugDeepUI,
	}
	s.tokens = make(map[string]bool)
	s.mu.Unlock()
	s.writeState(w)
}
