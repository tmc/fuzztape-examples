//go:build darwin && swiftcoveroverlay

package swiftcover

import "testing"

func TestProvider(t *testing.T) {
	t.Logf("zeroCoverage=%v", zeroCoverage)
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

func TestProviderWrongSize(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("snapshotCoverage accepted wrong buffer size")
		}
	}()
	snapshotCoverage(make([]byte, Buckets-1))
}
