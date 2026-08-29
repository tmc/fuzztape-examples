package contract

import (
	"bytes"
	"testing"
)

func TestCombinedVectorLayout(t *testing.T) {
	got := Combined([]byte{1, 3}, []byte{5, 8})
	want := []byte{1, 2, 4, 8}
	if !bytes.Equal(got, want) {
		t.Fatalf("Combined = %v, want %v", got, want)
	}
}

func TestCoordinatorWorkerSizeMismatch(t *testing.T) {
	if err := CheckWorkerSize(260, 259); err == nil {
		t.Fatal("size mismatch did not fail closed")
	}
	if err := CheckWorkerSize(260, 260); err != nil {
		t.Fatalf("equal sizes rejected: %v", err)
	}
}
