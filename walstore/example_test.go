package walstore_test

import (
	"fmt"

	"github.com/tmc/ftusageexample/walstore"
)

func Example() {
	vol := new(walstore.MemVolume)
	store, err := walstore.Open(vol, nil)
	if err != nil {
		panic(err)
	}
	defer store.Close()

	if err := store.Put("greeting", "hello"); err != nil {
		panic(err)
	}
	if err := store.Sync(); err != nil {
		panic(err)
	}

	val, ok := store.Get("greeting")
	fmt.Println(val, ok)

	// Output:
	// hello true
}
