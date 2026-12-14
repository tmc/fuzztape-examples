//go:build browserexp

package fullstackshop_test

import (
	"net/http/httptest"
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape-examples/fullstackshop"
	"github.com/tmc/fuzztape-ext/browsertest"
)

// TestShopBrowserDefaultOps exercises the embedded checkout UI with
// browsertest.DefaultOps and DefaultProperties (from work/exp-ui 13fb55f).
//
// Run with a local untracked go.work pointing at a github.com/tmc/fuzztape-ext checkout:
//
//	go test -tags=browserexp -v -run TestShopBrowserDefaultOps ./fullstackshop
func TestShopBrowserDefaultOps(t *testing.T) {
	srv := fullstackshop.NewServer(fullstackshop.Options{})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	b, err := browsertest.Open()
	if err != nil {
		t.Skipf("headless browser unavailable: %v", err)
	}
	defer b.Close()

	p, err := browsertest.NewPage(b, ts.URL)
	if err != nil {
		t.Fatalf("NewPage: %v", err)
	}

	m := fuzztape.Machine[*browsertest.Page]{
		Init:   p.Init,
		Ops:    browsertest.DefaultOps(browsertest.Actions{}),
		Check:  browsertest.Check(),
		Health: fuzztape.Health{AllowUnapplied: []string{"*"}},
	}
	m.Run(t, 30)
}

// TestShopBrowserScriptSkeleton is the wiring point for work/exp-browserscript
// once its txtar runner lands (driving testdata/shop.txtar against BugDeepUI).
func TestShopBrowserScriptSkeleton(t *testing.T) {
	t.Skip("waiting for work/exp-browserscript runner API; spec ready in testdata/shop.txtar")
}
