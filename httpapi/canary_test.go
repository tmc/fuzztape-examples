package httpapi

import (
	"fmt"
	"os"
	"slices"
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape-examples/internal/canarytest"
)

const canaryEnv = "HTTPAPI_CANARY"

// TestHTTPAPICanary proves that disabling the DELETE ownership check is caught
// organically from random inputs and shrinks to the 2-request sequence where
// one user creates note 1 and the other user deletes it.
func TestHTTPAPICanary(t *testing.T) {
	if os.Getenv(canaryEnv) == "discover" {
		canarytest.GuardChildDir(t, canaryEnv, "FuzzHTTPAPI")
		noteMachine(false).Run(t, 300)
		return
	}

	t.Run("discover", func(t *testing.T) {
		data := canarytest.Discover(t, canaryEnv, "discover", "TestHTTPAPICanary", "FuzzHTTPAPI", "-fuzztape.seed=1")
		var gotState *apiState
		mutant := noteMachine(false)
		origInit := mutant.Init
		mutant.Init = func(ft *fuzztape.T) *apiState {
			gotState = origInit(ft)
			return gotState
		}

		res := canarytest.CheckDual(t, noteMachine(true), mutant, data, fuzztape.PhaseApply)
		ops := canarytest.OpNames(res)
		t.Logf("mutant discovered and shrunk to %d bytes: ops=%q requests=%q failure=%s",
			len(data), ops, gotState.requests, res.Failure.Message)

		if want := []string{"create", "delete"}; !slices.Equal(ops, want) {
			t.Errorf("shrunk ops = %q, want %q", ops, want)
		}
		if res.Failure.Op != 1 {
			t.Errorf("failure op = %d, want 1", res.Failure.Op)
		}

		var owner, intruder string
		switch {
		case slices.Equal(gotState.requests, []string{"POST /notes as alice -> 201", "DELETE /notes/1 as bob -> 204"}):
			owner, intruder = "alice", "bob"
		case slices.Equal(gotState.requests, []string{"POST /notes as bob -> 201", "DELETE /notes/1 as alice -> 204"}):
			owner, intruder = "bob", "alice"
		default:
			t.Fatalf("requests = %q, want 2-request cross-user create+delete sequence", gotState.requests)
		}
		if want := fmt.Sprintf("DELETE /notes/1 as %s: got 204, want 404", intruder); res.Failure.Message != want {
			t.Errorf("failure message = %q, want %q (owner=%s)", res.Failure.Message, want, owner)
		}
	})
}
