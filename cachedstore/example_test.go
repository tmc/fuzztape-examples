package cachedstore

import (
	"fmt"
	"log"

	"github.com/tmc/fuzztape-examples/walstore"
)

// Without a scheduler, yields are no-ops and the store is an ordinary
// single-threaded key-value store. A key set to "" is still present.
func Example() {
	s, err := newStore(nil, new(walstore.MemVolume), nil, false)
	if err != nil {
		log.Fatal(err)
	}
	defer s.close()
	if err := s.put("a", ""); err != nil {
		log.Fatal(err)
	}
	v, ok := s.get("a")
	fmt.Printf("%q %v\n", v, ok)
	if err := s.delete("a"); err != nil {
		log.Fatal(err)
	}
	v, ok = s.get("a")
	fmt.Printf("%q %v\n", v, ok)
	// Output:
	// "" true
	// "" false
}
