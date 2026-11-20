package framedstream

import (
	"bytes"
	"fmt"
)

func Example() {
	var wire bytes.Buffer
	w := writer{dst: &wire}
	if err := w.append([]byte("hello")); err != nil {
		fmt.Println(err)
		return
	}
	if err := w.flush(); err != nil {
		fmt.Println(err)
		return
	}
	r := reader{src: &wire}
	msg, err := r.read()
	fmt.Printf("%s %v\n", msg, err)
	// Output: hello <nil>
}
