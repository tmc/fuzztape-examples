package workqueue

import (
	"sync"
	"testing"
)

type queueStep struct {
	op    string
	value int
	ok    bool
}

var sequentialQueueCases = []struct {
	name  string
	steps []queueStep
}{
	{
		name: "empty",
		steps: []queueStep{
			{"dequeue", 0, false},
			{"dequeue", 0, false},
		},
	},
	{
		name: "fifo",
		steps: []queueStep{
			{"enqueue", 10, true},
			{"enqueue", 20, true},
			{"enqueue", 30, true},
			{"dequeue", 10, true},
			{"dequeue", 20, true},
			{"dequeue", 30, true},
			{"dequeue", 0, false},
		},
	},
	{
		name: "full preserves contents",
		steps: []queueStep{
			{"enqueue", 1, true},
			{"enqueue", 2, true},
			{"enqueue", 3, true},
			{"enqueue", 4, false},
			{"enqueue", 5, false},
			{"dequeue", 1, true},
			{"dequeue", 2, true},
			{"dequeue", 3, true},
			{"dequeue", 0, false},
		},
	},
	{
		name: "wraparound",
		steps: []queueStep{
			{"enqueue", 1, true},
			{"enqueue", 2, true},
			{"enqueue", 3, true},
			{"dequeue", 1, true},
			{"dequeue", 2, true},
			{"enqueue", 4, true},
			{"enqueue", 5, true},
			{"enqueue", 6, false},
			{"dequeue", 3, true},
			{"enqueue", 6, true},
			{"dequeue", 4, true},
			{"dequeue", 5, true},
			{"dequeue", 6, true},
			{"dequeue", 0, false},
			{"enqueue", 7, true},
			{"dequeue", 7, true},
			{"dequeue", 0, false},
		},
	},
	{
		name: "zero and duplicates",
		steps: []queueStep{
			{"enqueue", 0, true},
			{"enqueue", 7, true},
			{"enqueue", 7, true},
			{"dequeue", 0, true},
			{"dequeue", 7, true},
			{"dequeue", 7, true},
			{"dequeue", 0, false},
		},
	},
}

func runSequentialQueueCases(t *testing.T, mode mutantMode) {
	for _, tt := range sequentialQueueCases {
		t.Run(tt.name, func(t *testing.T) {
			q := queue{mutant: mode}
			for i, s := range tt.steps {
				switch s.op {
				case "enqueue":
					if ok := q.enqueue(s.value); ok != s.ok {
						t.Fatalf("step %d: enqueue(%d) = %v, want %v", i, s.value, ok, s.ok)
					}
				case "dequeue":
					if value, ok := q.dequeue(); value != s.value || ok != s.ok {
						t.Fatalf("step %d: dequeue() = (%d, %v), want (%d, %v)", i, value, ok, s.value, s.ok)
					}
				default:
					t.Fatalf("step %d: unknown operation %q", i, s.op)
				}
			}
		})
	}
}

func TestQueue(t *testing.T) {
	runSequentialQueueCases(t, mutantNone)
}

// TestQueueSplitDequeueSequential proves the concurrency-only mutant passes
// every single-threaded test case; only concurrent interleaving breaks it.
func TestQueueSplitDequeueSequential(t *testing.T) {
	runSequentialQueueCases(t, mutantSplitDequeue)
}

func TestQueueConcurrent(t *testing.T) {
	const (
		producers = 4
		consumers = 3
		attempts  = 64
	)
	var q queue
	if !q.enqueue(0) {
		t.Fatal("enqueue into empty queue failed")
	}
	accepted := make([][]int, producers)
	removed := make([][]int, consumers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for p := range producers {
		wg.Go(func() {
			<-start
			for i := range attempts {
				value := 1 + p*attempts + i
				if q.enqueue(value) {
					accepted[p] = append(accepted[p], value)
				}
			}
		})
	}
	for c := range consumers {
		wg.Go(func() {
			<-start
			for range attempts {
				if value, ok := q.dequeue(); ok {
					removed[c] = append(removed[c], value)
				}
			}
		})
	}
	close(start)
	wg.Wait()

	want := map[int]bool{0: true}
	for _, values := range accepted {
		for _, value := range values {
			want[value] = true
		}
	}
	got := make(map[int]bool)
	record := func(value int) {
		t.Helper()
		if !want[value] {
			t.Errorf("dequeued value %d was never accepted", value)
		}
		if got[value] {
			t.Errorf("dequeued value %d more than once", value)
		}
		got[value] = true
	}
	for _, values := range removed {
		for _, value := range values {
			record(value)
		}
	}
	for range capacity {
		value, ok := q.dequeue()
		if !ok {
			break
		}
		record(value)
	}
	if value, ok := q.dequeue(); value != 0 || ok {
		t.Errorf("dequeue after bounded drain = (%d, %v), want (0, false)", value, ok)
	}
	for value := range want {
		if !got[value] {
			t.Errorf("accepted value %d was lost", value)
		}
	}
}
