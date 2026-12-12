package fullstackshop_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"

	"github.com/tmc/fuzztape-examples/fullstackshop"
)

func Example() {
	srv := fullstackshop.NewServer(fullstackshop.Options{})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	_, _ = ts.Client().Post(ts.URL+"/api/cart/add", "application/json", bytes.NewBufferString(`{"price_cents":4000}`))
	_, _ = ts.Client().Post(ts.URL+"/api/promo", "application/json", bytes.NewBufferString(`{"code":"SAVE10"}`))
	snap := srv.Snapshot()
	fmt.Printf("items=%d total=%d\n", snap.Items, snap.TotalCents)
	// Output: items=1 total=3600
}

func ExampleOptions() {
	opts := fullstackshop.Options{BugDeepUI: true}
	fmt.Println(opts.BugDeepUI)
	// Output: true
}

func ExampleOrder() {
	o := fullstackshop.Order{Token: "ord-1", Items: 1, SubtotalCents: 4000, TotalCents: 4000}
	fmt.Printf("%s %d\n", o.Token, o.TotalCents)
	// Output: ord-1 4000
}

func ExampleState() {
	s := fullstackshop.State{Step: "browse", Shipping: "standard"}
	fmt.Printf("%s/%s\n", s.Step, s.Shipping)
	// Output: browse/standard
}

func ExampleNewServer() {
	srv := fullstackshop.NewServer(fullstackshop.Options{})
	fmt.Println(srv.Snapshot().Step)
	// Output: browse
}

func ExampleServer() {
	var srv *fullstackshop.Server = fullstackshop.NewServer(fullstackshop.Options{})
	fmt.Println(srv.Snapshot().Shipping)
	// Output: standard
}

func ExampleServer_Handler() {
	srv := fullstackshop.NewServer(fullstackshop.Options{})
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/state", nil))
	var st fullstackshop.State
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	fmt.Println(rec.Code, st.Step)
	// Output: 200 browse
}

func ExampleServer_Snapshot() {
	srv := fullstackshop.NewServer(fullstackshop.Options{})
	fmt.Println(srv.Snapshot().Items)
	// Output: 0
}

func ExampleEvalPromo() {
	fmt.Println(fullstackshop.EvalPromo(10000, "SAVE10", false))
	fmt.Println(fullstackshop.EvalPromo(10000, "STACK25", false))
	// Output:
	// 1000
	// 2500
}
