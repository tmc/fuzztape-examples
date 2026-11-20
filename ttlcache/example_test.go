package ttlcache

import "fmt"

func Example() {
	var c cache
	c.put("a", "old", 2)
	c.advance(1)
	c.update("a", "fresh", 3)
	c.advance(1) // old expiration fires at time 2
	fmt.Println(c.get("a"))
	c.advance(2) // current expiration fires at time 4
	fmt.Println(c.get("a"))
	// Output:
	// fresh true
	//  false
}
