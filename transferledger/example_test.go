package transferledger

import "fmt"

func Example() {
	var l ledger
	from, _ := l.create(6)
	to, _ := l.create(7)
	fmt.Println(l.transfer(from, to, 2))
	fmt.Println(l.transfer(from, to, 1))
	fmt.Println(l.balance(from))
	fmt.Println(l.balance(to))
	// Output:
	// <nil>
	// insufficient capacity
	// 4 <nil>
	// 9 <nil>
}
