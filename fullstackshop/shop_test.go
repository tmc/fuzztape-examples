package fullstackshop_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape-examples/fullstackshop"
	"github.com/tmc/fuzztape-examples/internal/canarytest"
)

type shopHarness struct {
	srv    *fullstackshop.Server
	ts     *httptest.Server
	client *http.Client
	tokens map[string]bool
	orders int
}

func (h *shopHarness) post(t *fuzztape.T, path string, body any) int {
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal %s: %v", path, err)
	}
	resp, err := h.client.Post(h.ts.URL+path, "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	defer resp.Body.Close()
	return resp.StatusCode
}

func shopMachine(opts fullstackshop.Options) fuzztape.Machine[*shopHarness] {
	return fuzztape.Machine[*shopHarness]{
		Init: func(t *fuzztape.T) *shopHarness {
			srv := fullstackshop.NewServer(opts)
			ts := httptest.NewServer(srv.Handler())
			t.Cleanup(ts.Close)
			return &shopHarness{
				srv:    srv,
				ts:     ts,
				client: ts.Client(),
				tokens: make(map[string]bool),
			}
		},
		Ops: []fuzztape.Op[*shopHarness]{
			{Name: "add", Apply: func(t *fuzztape.T, h *shopHarness) {
				price := fuzztape.Pick(t.Tape, []int{4000, 10000})
				if code := h.post(t, "/api/cart/add", map[string]int{"price_cents": price}); code != http.StatusOK {
					t.Fatalf("add(%d): got %d", price, code)
				}
			}},
			{Name: "shipping", Apply: func(t *fuzztape.T, h *shopHarness) {
				method := fuzztape.Pick(t.Tape, []string{"standard", "express"})
				if code := h.post(t, "/api/shipping", map[string]string{"method": method}); code != http.StatusOK {
					t.Fatalf("shipping(%s): got %d", method, code)
				}
			}},
			{Name: "promo", Apply: func(t *fuzztape.T, h *shopHarness) {
				code := fuzztape.Pick(t.Tape, []string{"", "SAVE10", "VIP50", "STACK25"})
				if st := h.post(t, "/api/promo", map[string]string{"code": code}); st != http.StatusOK {
					t.Fatalf("promo(%q): got %d", code, st)
				}
			}},
			{Name: "checkout", Apply: func(t *fuzztape.T, h *shopHarness) {
				tok := fuzztape.Pick(t.Tape, []string{"ord-1", "ord-2"})
				st := h.post(t, "/api/checkout", map[string]string{"token": tok})
				snap := h.srv.Snapshot()
				if snap.Items == 0 {
					if st != http.StatusConflict {
						t.Fatalf("checkout empty cart: got %d, want 409", st)
					}
					return
				}
				if st != http.StatusOK {
					t.Fatalf("checkout(%s): got %d, want 200", tok, st)
				}
				if !h.tokens[tok] {
					h.tokens[tok] = true
					h.orders++
				}
			}},
		},
		Check: func(t *fuzztape.T, h *shopHarness) {
			snap := h.srv.Snapshot()
			if snap.TotalCents < 0 {
				t.Fatalf("negative total: subtotal=%d discount=%d total=%d promo=%q",
					snap.SubtotalCents, snap.DiscountCents, snap.TotalCents, snap.Promo)
			}
			if len(snap.Orders) != h.orders {
				t.Fatalf("order count mismatch: got %d, want %d (duplicate token charge)",
					len(snap.Orders), h.orders)
			}
		},
		Name:   "FuzzShopAPI",
		MaxOps: 10,
	}
}

func TestShopAPI(t *testing.T) {
	var opts fullstackshop.Options
	switch os.Getenv("FULLSTACKSHOP_BUG") {
	case "double-charge":
		canarytest.GuardChildDir(t, "FULLSTACKSHOP_BUG", "FuzzShopAPI")
		opts.BugBackendDoubleCharge = true
	case "c-discount":
		canarytest.GuardChildDir(t, "FULLSTACKSHOP_BUG", "FuzzShopAPI")
		opts.BugCDiscountOverflow = true
	}
	shopMachine(opts).Run(t, 200)
}

func TestShopCanaries(t *testing.T) {
	if os.Getenv("FULLSTACKSHOP_BUG") != "" {
		t.Skip("canary child")
	}

	t.Run("backend-double-charge", func(t *testing.T) {
		seed := canarytest.Discover(t, "FULLSTACKSHOP_BUG", "double-charge", "TestShopAPI", "FuzzShopAPI", "-fuzztape.seed=1")
		res := canarytest.CheckDual(t,
			shopMachine(fullstackshop.Options{}),
			shopMachine(fullstackshop.Options{BugBackendDoubleCharge: true}),
			seed,
		)
		if len(res.Records) > 4 {
			t.Errorf("expected shrunk <=4 ops, got %v", res.Records)
		}
		t.Logf("shrunk %d bytes: %d ops (%v)", len(seed), len(res.Records), res.Failure)
	})

	t.Run("c-discount-overflow", func(t *testing.T) {
		seed := canarytest.Discover(t, "FULLSTACKSHOP_BUG", "c-discount", "TestShopAPI", "FuzzShopAPI", "-fuzztape.seed=1")
		res := canarytest.CheckDual(t,
			shopMachine(fullstackshop.Options{}),
			shopMachine(fullstackshop.Options{BugCDiscountOverflow: true}),
			seed,
		)
		if len(res.Records) > 4 {
			t.Errorf("expected shrunk <=4 ops, got %v", res.Records)
		}
		t.Logf("shrunk %d bytes: %d ops (%v)", len(seed), len(res.Records), res.Failure)
	})
}

func FuzzShopAPI(f *testing.F) {
	shopMachine(fullstackshop.Options{}).Fuzz(f)
}
