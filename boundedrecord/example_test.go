package boundedrecord_test

import (
	"fmt"
	"strings"

	"github.com/tmc/fuzztape-examples/boundedrecord"
)

func Example() {
	payload, err := boundedrecord.Read(strings.NewReader("\x00\x05hello"))
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(string(payload))
	// Output: hello
}

func ExampleRead() {
	r := strings.NewReader("\x00\x05hello\x00\x05world")
	for range 2 {
		payload, err := boundedrecord.Read(r)
		if err != nil {
			fmt.Println(err)
			return
		}
		fmt.Println(string(payload))
	}
	// Output:
	// hello
	// world
}
