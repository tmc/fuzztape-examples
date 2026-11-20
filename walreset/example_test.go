package walreset

import "fmt"

// A write after a complete checkpoint resets the WAL and starts a new
// generation; the next checkpoint copies its frame into the database.
func Example() {
	s := newStore(nil, false)
	s.write(2)
	fmt.Println(s.generation, s.wal, s.backfill, s.db)
	s.checkpoint()
	fmt.Println(s.generation, s.wal, s.backfill, s.db)
	// Output:
	// 2 [{2 2}] 0 [1 0 0 0]
	// 2 [{2 2}] 1 [1 0 2 0]
}
