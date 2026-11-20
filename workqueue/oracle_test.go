package workqueue

import (
	"testing"

	"github.com/tmc/fuzztape/linear"
)

func TestFIFOOracle(t *testing.T) {
	type history = linear.History[call, result]
	enqueue := func(h *history, value int, ok bool) {
		op := h.Start("enqueue", call{Kind: opEnqueue, Value: value})
		op.Done(h, result{OK: ok})
	}
	dequeue := func(h *history, value int, ok bool) {
		op := h.Start("dequeue", call{Kind: opDequeue})
		op.Done(h, result{Value: value, OK: ok})
	}
	fill := func(h *history) {
		for value := 1; value <= capacity; value++ {
			enqueue(h, value, true)
		}
	}
	// This is the retained tape's interval order: [0,1), [2,4), [3,5).
	overlap := func(h *history, value int) {
		enqueue(h, 1, true)
		e := h.Start("enqueue", call{Kind: opEnqueue, Value: 2})
		d := h.Start("dequeue", call{Kind: opDequeue})
		e.Done(h, result{OK: true})
		d.Done(h, result{Value: value, OK: true})
	}
	tests := []struct {
		name    string
		history func(*history)
		want    bool
	}{
		{
			name: "strict fifo",
			history: func(h *history) {
				enqueue(h, 1, true)
				enqueue(h, 2, true)
				dequeue(h, 1, true)
				dequeue(h, 2, true)
			},
			want: true,
		},
		{
			name: "strict newest rejected",
			history: func(h *history) {
				enqueue(h, 1, true)
				enqueue(h, 2, true)
				dequeue(h, 2, true)
			},
		},
		{
			name: "overlapping enqueues may reverse",
			history: func(h *history) {
				a := h.Start("enqueue", call{Kind: opEnqueue, Value: 1})
				b := h.Start("enqueue", call{Kind: opEnqueue, Value: 2})
				a.Done(h, result{OK: true})
				b.Done(h, result{OK: true})
				dequeue(h, 2, true)
				dequeue(h, 1, true)
			},
			want: true,
		},
		{
			name:    "fixed tape intervals",
			history: func(h *history) { overlap(h, 1) },
			want:    true,
		},
		{
			name:    "mutant tape intervals",
			history: func(h *history) { overlap(h, 2) },
		},
		{
			name:    "premature full rejected",
			history: func(h *history) { enqueue(h, 1, false) },
		},
		{
			name: "full refusal preserves contents",
			history: func(h *history) {
				fill(h)
				enqueue(h, capacity+1, false)
				for value := 1; value <= capacity; value++ {
					dequeue(h, value, true)
				}
				dequeue(h, 0, false)
			},
			want: true,
		},
		{
			name: "full success rejected",
			history: func(h *history) {
				fill(h)
				enqueue(h, capacity+1, true)
			},
		},
		{
			name:    "empty refusal accepted",
			history: func(h *history) { dequeue(h, 0, false) },
			want:    true,
		},
		{
			name:    "empty payload rejected",
			history: func(h *history) { dequeue(h, 1, false) },
		},
		{
			name:    "empty success rejected",
			history: func(h *history) { dequeue(h, 0, true) },
		},
		{
			name: "enqueue payload rejected",
			history: func(h *history) {
				op := h.Start("enqueue", call{Kind: opEnqueue, Value: 1})
				op.Done(h, result{Value: 1, OK: true})
			},
		},
		{
			name: "zero is an item",
			history: func(h *history) {
				enqueue(h, 0, true)
				dequeue(h, 0, true)
				dequeue(h, 0, false)
			},
			want: true,
		},
		{
			name: "wraparound over more than capacity items",
			history: func(h *history) {
				enqueue(h, 1, true)
				enqueue(h, 2, true)
				enqueue(h, 3, true)
				dequeue(h, 1, true)
				enqueue(h, 4, true)
				dequeue(h, 2, true)
				enqueue(h, 5, true)
				dequeue(h, 3, true)
				dequeue(h, 4, true)
				dequeue(h, 5, true)
				dequeue(h, 0, false)
			},
			want: true,
		},
		{
			name: "concurrent full enqueue and dequeue overlap",
			history: func(h *history) {
				fill(h)
				e := h.Start("enqueue", call{Kind: opEnqueue, Value: 4})
				d := h.Start("dequeue", call{Kind: opDequeue})
				e.Done(h, result{OK: false})
				d.Done(h, result{Value: 1, OK: true})
			},
			want: true,
		},
		{
			name: "concurrent empty dequeue and enqueue overlap",
			history: func(h *history) {
				d := h.Start("dequeue", call{Kind: opDequeue})
				e := h.Start("enqueue", call{Kind: opEnqueue, Value: 7})
				d.Done(h, result{OK: false})
				e.Done(h, result{OK: true})
				dequeue(h, 7, true)
			},
			want: true,
		},
		{
			name: "duplicate concurrent dequeue rejected",
			history: func(h *history) {
				enqueue(h, 1, true)
				d1 := h.Start("dequeue", call{Kind: opDequeue})
				d2 := h.Start("dequeue", call{Kind: opDequeue})
				d1.Done(h, result{Value: 1, OK: true})
				d2.Done(h, result{Value: 1, OK: true})
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var h history
			tt.history(&h)
			if _, ok := linear.Check(&h, reference{}, step); ok != tt.want {
				t.Fatalf("linear.Check = %v, want %v; history:\n%s", ok, tt.want, &h)
			}
		})
	}
}
