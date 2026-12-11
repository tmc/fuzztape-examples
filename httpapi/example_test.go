package httpapi_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/tmc/fuzztape-examples/httpapi"
)

func Example() {
	srv := httpapi.NewServer(map[string]string{
		"tok-alice": "alice",
		"tok-bob":   "bob",
	})
	h := srv.Handler()

	req := httptest.NewRequest("POST", "/notes", strings.NewReader(`{"body":"hello"}`))
	req.Header.Set("Authorization", "Bearer tok-alice")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	fmt.Println("create:", rec.Code)

	del := httptest.NewRequest("DELETE", "/notes/1", nil)
	del.Header.Set("Authorization", "Bearer tok-bob")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, del)
	fmt.Println("bob delete:", rec.Code)

	// Output:
	// create: 201
	// bob delete: 404
}

func ExampleNote() {
	n := httpapi.Note{Owner: "alice", Body: "hello"}
	fmt.Printf("%s: %s\n", n.Owner, n.Body)
	// Output: alice: hello
}

func ExampleNewServer() {
	srv := httpapi.NewServer(map[string]string{"tok-alice": "alice"})
	fmt.Println("notes:", len(srv.Snapshot()))
	// Output: notes: 0
}

func ExampleServer() {
	srv := httpapi.NewServer(map[string]string{"tok-alice": "alice"})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	req, err := http.NewRequest("GET", ts.URL+"/notes", nil)
	if err != nil {
		fmt.Println(err)
		return
	}
	req.Header.Set("Authorization", "Bearer tok-alice")
	resp, err := ts.Client().Do(req)
	if err != nil {
		fmt.Println(err)
		return
	}
	defer resp.Body.Close()
	fmt.Println("status:", resp.StatusCode)
	// Output: status: 200
}

func ExampleServer_Handler() {
	srv := httpapi.NewServer(map[string]string{"tok-alice": "alice"})
	req := httptest.NewRequest("GET", "/notes", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	fmt.Println("anonymous:", rec.Code)
	// Output: anonymous: 401
}

func ExampleServer_Snapshot() {
	srv := httpapi.NewServer(map[string]string{"tok-alice": "alice"})
	req := httptest.NewRequest("POST", "/notes", strings.NewReader(`{"body":"hi"}`))
	req.Header.Set("Authorization", "Bearer tok-alice")
	srv.Handler().ServeHTTP(httptest.NewRecorder(), req)

	snap := srv.Snapshot()
	fmt.Println(snap[1].Owner, snap[1].Body)
	// Output: alice hi
}
