package walstore_test

import (
	"fmt"
	"log"

	"github.com/tmc/fuzztape-examples/walstore"
)

func Example() {
	vol := new(walstore.MemVolume)
	store, err := walstore.Open(vol, nil)
	if err != nil {
		log.Fatal(err)
	}
	defer store.Close()

	if err := store.Put("greeting", "hello"); err != nil {
		log.Fatal(err)
	}
	if err := store.Sync(); err != nil {
		log.Fatal(err)
	}

	val, ok := store.Get("greeting")
	fmt.Println(val, ok)

	// Output:
	// hello true
}

// A crash loses only what was written after the last Sync. Cutting
// every segment back to its synced size is the most a crash may take.
func ExampleMemVolume_Crash() {
	vol := new(walstore.MemVolume)
	store, err := walstore.Open(vol, nil)
	if err != nil {
		log.Fatal(err)
	}
	if err := store.Put("a", "synced"); err != nil {
		log.Fatal(err)
	}
	if err := store.Sync(); err != nil {
		log.Fatal(err)
	}
	if err := store.Put("b", "unsynced"); err != nil {
		log.Fatal(err)
	}

	// Power loss: the store is never closed.
	for _, name := range store.Segments() {
		if err := vol.Crash(name, vol.SyncedSize(name)); err != nil {
			log.Fatal(err)
		}
	}

	store, err = walstore.Open(vol, nil)
	if err != nil {
		log.Fatal(err)
	}
	defer store.Close()
	fmt.Println(store.Snapshot())

	// Output:
	// map[a:synced]
}
