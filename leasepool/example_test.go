package leasepool

import "fmt"

func Example() {
	outstanding := 0
	p := newPool(
		func(int) { outstanding++ },
		func(int) { outstanding-- },
	)
	l, err := p.open(nil, nil)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println("live:", p.live())
	if err := l.close(); err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println("outstanding:", outstanding)
	// Output:
	// live: [0]
	// outstanding: 0
}
