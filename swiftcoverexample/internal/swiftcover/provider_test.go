//go:build swiftcoveroverlay

package swiftcover

import "testing"

func TestProvider(t *testing.T) {
	Reset()
	Step(0x81)
	raw := Snapshot()
	if raw == [Buckets]byte{} {
		t.Fatal("provider test did not execute instrumented Swift")
	}
	var got [Buckets]byte
	for i := range got {
		got[i] = 255
	}
	snapshotCoverage(got[:])
	want := raw
	if zeroCoverage {
		want = [Buckets]byte{}
	}
	if got != want {
		t.Fatal("provider returned incorrect counters")
	}
}
