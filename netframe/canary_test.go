package netframe

import (
	"os"
	"strings"
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape-examples/internal/canarytest"
)

func TestNetFrameCanary(t *testing.T) {
	const canaryEnv = "NETFRAME_CANARY"
	switch os.Getenv(canaryEnv) {
	case "reuse":
		canarytest.GuardChildDir(t, canaryEnv, "FuzzNetFrame")
		rpcMachine(bugReuseOnTimeout).Run(t, 400)
		return
	case "newid":
		canarytest.GuardChildDir(t, canaryEnv, "FuzzNetFrame")
		rpcMachine(bugNewIDOnRetry).Run(t, 400)
		return
	}

	cases := []struct {
		name  string
		value string
		bug   bugMode
		shape []string
	}{
		{
			name:  "reuse-on-timeout",
			value: "reuse",
			bug:   bugReuseOnTimeout,
			shape: []string{"add|get", "conn_fault", "add|get"},
		},
		{
			name:  "new-id-on-retry",
			value: "newid",
			bug:   bugNewIDOnRetry,
			shape: []string{"add|get", "conn_fault", "add"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := canarytest.Discover(t, canaryEnv, tc.value, "TestNetFrameCanary", "FuzzNetFrame", "-fuzztape.seed=1")
			res := canarytest.CheckDual(t, rpcMachine(bugNone), rpcMachine(tc.bug), data, fuzztape.PhaseApply, fuzztape.PhaseCheck)
			ops := canarytest.OpNames(res)
			t.Logf("%s discovered and shrunk to %d bytes (%v): %s", tc.name, len(data), ops, res.Failure.Message)
			if !canarytest.HasShape(ops, tc.shape, true) {
				t.Errorf("shrunk ops %v lack shape %v", ops, tc.shape)
			}
			if tc.bug == bugReuseOnTimeout && !strings.Contains(res.Failure.Message, "i/o timeout") && !strings.Contains(res.Failure.Message, "mismatched reply") {
				t.Errorf("unexpected failure for reuse-on-timeout: %s", res.Failure.Message)
			}
			if tc.bug == bugNewIDOnRetry && !strings.Contains(res.Failure.Message, "want") {
				t.Errorf("unexpected failure for new-id-on-retry: %s", res.Failure.Message)
			}
		})
	}
}
