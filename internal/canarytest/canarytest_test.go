package canarytest

import (
	"slices"
	"testing"

	"github.com/tmc/fuzztape"
)

func TestHasShape(t *testing.T) {
	tests := []struct {
		name      string
		ops       []string
		shape     []string
		matchLast bool
		want      bool
	}{
		{
			name:      "exact_with_last",
			ops:       []string{"crash", "put", "reopen"},
			shape:     []string{"crash", "put|delete", "reopen|crash"},
			matchLast: true,
			want:      true,
		},
		{
			name:      "subsequence_with_last",
			ops:       []string{"put", "crash", "sync", "delete", "reopen"},
			shape:     []string{"crash", "put|delete", "reopen|crash"},
			matchLast: true,
			want:      true,
		},
		{
			name:      "wrong_last",
			ops:       []string{"crash", "put", "reopen", "sync"},
			shape:     []string{"crash", "put|delete", "reopen|crash"},
			matchLast: true,
			want:      false,
		},
		{
			name:      "trailing_allowed_when_matchLast_false",
			ops:       []string{"write_huge_header", "open", "open"},
			shape:     []string{"write_huge_header", "open"},
			matchLast: false,
			want:      true,
		},
		{
			name:      "missing_element",
			ops:       []string{"crash", "reopen"},
			shape:     []string{"crash", "put|delete", "reopen|crash"},
			matchLast: true,
			want:      false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := HasShape(tt.ops, tt.shape, tt.matchLast); got != tt.want {
				t.Errorf("HasShape(%v, %v, %v) = %v, want %v", tt.ops, tt.shape, tt.matchLast, got, tt.want)
			}
		})
	}
}

func TestOpNames(t *testing.T) {
	r := fuzztape.Result{
		Records: []fuzztape.Record{{Name: "a"}, {Name: "b"}},
	}
	if got, want := OpNames(r), []string{"a", "b"}; !slices.Equal(got, want) {
		t.Errorf("OpNames = %v, want %v", got, want)
	}
}
