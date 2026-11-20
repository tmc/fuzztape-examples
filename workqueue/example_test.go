package workqueue

import "fmt"

func Example() {
	var q queue
	fmt.Println(q.enqueue(7))
	fmt.Println(q.dequeue())
	fmt.Println(q.dequeue())
	// Output:
	// true
	// 7 true
	// 0 false
}
