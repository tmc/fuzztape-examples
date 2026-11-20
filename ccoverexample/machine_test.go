package ccoverexample

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/tmc/ftusageexample/ccoverexample/internal/ccover"
	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/model"
	"github.com/tmc/fuzztape/trace"
)

// canaryEnabled gates the planted revoked-commit oracle so default
// `go test -fuzz=FuzzMachine` and `go test ./...` run cleanly without
// poisoning testdata/fuzz/FuzzMachine/. Set CCOVER_CANARY=1 in coverage
// matrix arms and TestRevokedCommitCanary to arm the C-only bug check.
var canaryEnabled = os.Getenv("CCOVER_CANARY") == "1"

// machineSnapshot is the observable (phase, depth) state compared by model.Pair.
type machineSnapshot struct {
	phase int
	depth int
}

// sutState wraps the C state machine under test.
type sutState struct{}

func (s *sutState) step(input byte) machineSnapshot {
	ccover.Step(input)
	return machineSnapshot{
		phase: ccover.Phase(),
		depth: ccover.Depth(),
	}
}

// refModel is the pure Go reference implementation of the C state machine.
// It is obviously correct and tracks both expected phase and depth.
type refModel struct {
	phase int
	depth int
}

func newRefModel() *refModel {
	return &refModel{}
}

func (m *refModel) step(input byte) machineSnapshot {
	switch {
	case m.phase == 0 && input == 1:
		m.phase = 1
	case m.phase == 1 && input == 2:
		m.phase = 2
	case m.phase == 2 && input == 3:
		m.depth = 3
		m.phase = 3
	case m.phase == 3 && input == 1:
		m.phase = 4
	case m.phase == 4 && input == 2:
		// Revoked commit does not change phase or depth.
	case input == 0:
		m.phase = 0
	}
	return machineSnapshot{phase: m.phase, depth: m.depth}
}

type pair = model.Pair[*sutState, *refModel]

var machine = fuzztape.Machine[pair]{
	Name: "FuzzMachine",
	Init: model.Init(
		func(t *fuzztape.T) *sutState {
			ccover.ResetMachine()
			return new(sutState)
		},
		func(t *fuzztape.T) *refModel {
			return newRefModel()
		},
	),
	Ops: []fuzztape.Op[pair]{
		model.Op("step", func(t *fuzztape.Tape) byte { return t.Byte() },
			(*sutState).step,
			(*refModel).step,
		),
	},
	Check: func(t *fuzztape.T, p pair) {
		if canaryEnabled && ccover.RevokedCommit() {
			t.Fatalf("C target committed a privileged write after revocation")
		}
	},
	MaxOps: 8,
}

// biasedInput favors the state machine's transition bytes (0..3) while still
// sampling arbitrary bytes uniformly, so deterministic Machine.Run tests reach
// deep phases (>= 3) reliably without distorting FuzzMachine's C-coverage experiment.
var biasedInput = fuzztape.OneOf(
	fuzztape.Weighted([]byte{0, 1, 2, 3}, []int{1, 4, 4, 4}),
	fuzztape.Weighted([]byte{0, 1, 2, 3}, []int{1, 4, 4, 4}),
	fuzztape.Weighted([]byte{0, 1, 2, 3}, []int{1, 4, 4, 4}),
	func(t *fuzztape.Tape) byte { return t.Byte() },
)

var diffMachine = fuzztape.Machine[pair]{
	Init: machine.Init,
	Ops: []fuzztape.Op[pair]{
		model.Op("step", biasedInput,
			(*sutState).step,
			(*refModel).step,
		),
	},
	Check:  machine.Check,
	MaxOps: 8,
}

func FuzzMachine(f *testing.F) {
	// Each operation consumes one selector and one C input byte. The canary
	// needs five operations: open, authenticate, stage, revoke, commit.
	// The seed opens the transaction only. C feedback must retain the four
	// remaining C-only prefixes before it can reach the canary.
	f.Add([]byte{0, 1})
	machine.Fuzz(f)
}

func TestMachine(t *testing.T) {
	maxPhase := 0
	m := diffMachine
	origCheck := m.Check
	m.Check = func(t *fuzztape.T, p pair) {
		if origCheck != nil {
			origCheck(t, p)
		}
		if ph := ccover.Phase(); ph > maxPhase {
			maxPhase = ph
		}
	}
	m.Run(t, 2000)
	if maxPhase < 3 {
		t.Fatalf("biased differential test reached max phase %d, want >= 3", maxPhase)
	}
}

func TestReplayDeepPath(t *testing.T) {
	input := []byte{0, 1, 0, 2, 0, 3}
	machine.Replay(t, input)
	if got := ccover.Depth(); got != 3 {
		t.Fatalf("depth after replay = %d, want 3", got)
	}
}

func TestTraceReproMatchesRegressionFile(t *testing.T) {
	data := []byte{0, 1, 0, 2, 0, 3, 0, 1, 0, 2}
	ops := machine.Trace(t, data)
	want := trace.File("ccoverexample", "TestRevokedCommitRegression", "machine", data, ops)
	got, err := os.ReadFile("regression_test.go")
	if err != nil {
		t.Fatalf("read regression_test.go: %v", err)
	}
	if string(got) != want {
		t.Fatalf("regression_test.go drifted from trace.File output:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestRevokedCommitCanary(t *testing.T) {
	input := []byte{0, 1, 0, 2, 0, 3, 0, 1, 0, 2}
	if os.Getenv("CCOVER_CANARY") == "1" {
		m := machine
		m.Name = ""
		m.Replay(t, input)
		return
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestRevokedCommitCanary$")
	cmd.Dir = t.TempDir()
	cmd.Env = withEnv(os.Environ(), "CCOVER_CANARY", "1")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("planted C authorization bug was not found; output:\n%s", out)
	}
	if !strings.Contains(string(out), "committed a privileged write after revocation") {
		t.Fatalf("canary failed without the C oracle:\n%s", out)
	}
}

func TestDifferentialWrongAnswerCanary(t *testing.T) {
	if os.Getenv("CCOVER_DIFF_CANARY") == "1" {
		m := diffMachine
		m.Name = ""
		m.Run(t, 2000)
		return
	}

	out, err := runMutatedTest(t, "-DCCOVER_PHASE_BUG", "TestDifferentialWrongAnswerCanary", "CCOVER_DIFF_CANARY")
	if err == nil {
		t.Fatalf("C phase/depth mutant was not found by model.Pair; output:\n%s", out)
	}
	if !strings.Contains(out, "model says") {
		t.Fatalf("differential failure output missing model mismatch:\n%s", out)
	}
}

// runMutatedTest compiles csource/target.c with extraCFlag, links a fresh test
// binary in a temporary directory, and executes testName inside an isolated
// temp working directory with envVar=1 so no files are written to the repo.
func runMutatedTest(t *testing.T, extraCFlag, testName, envVar string) (string, error) {
	t.Helper()
	pkgDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	tmp := t.TempDir()
	obj := filepath.Join(tmp, "target.o")
	archive := filepath.Join(tmp, "libmutant.a")
	testBin := filepath.Join(tmp, "mutant.test")

	cc := exec.Command("clang", "-c", "-O2", "-fsanitize-coverage=trace-pc-guard", extraCFlag,
		"-I"+filepath.Join(pkgDir, "internal", "ccover"),
		filepath.Join(pkgDir, "csource", "target.c"),
		"-o", obj)
	if out, err := cc.CombinedOutput(); err != nil {
		t.Fatalf("clang %s: %v\n%s", extraCFlag, err, out)
	}

	ar := exec.Command("ar", "rcs", archive, obj)
	if out, err := ar.CombinedOutput(); err != nil {
		t.Fatalf("ar %s: %v\n%s", archive, err, out)
	}

	ldflags := archive
	if runtime.GOOS == "darwin" {
		ldflags += " -Wl,-no_warn_duplicate_libraries"
	}

	goTool := filepath.Join(runtime.GOROOT(), "bin", "go")
	build := exec.Command(goTool, "test", "-c", "-o", testBin, ".")
	build.Dir = pkgDir
	build.Env = withEnv(os.Environ(), "CGO_LDFLAGS", ldflags, "GOWORK", "off")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go test -c (%s): %v\n%s", extraCFlag, err, out)
	}

	run := exec.Command(testBin, "-test.run=^"+testName+"$")
	run.Dir = t.TempDir()
	run.Env = withEnv(os.Environ(), envVar, "1")
	out, err := run.CombinedOutput()
	return string(out), err
}

func withEnv(base []string, kv ...string) []string {
	out := make([]string, 0, len(base)+len(kv)/2)
	skip := make(map[string]bool, len(kv)/2)
	for i := 0; i < len(kv); i += 2 {
		skip[kv[i]] = true
	}
	for _, entry := range base {
		if k, _, ok := strings.Cut(entry, "="); ok && skip[k] {
			continue
		}
		out = append(out, entry)
	}
	for i := 0; i < len(kv); i += 2 {
		out = append(out, kv[i]+"="+kv[i+1])
	}
	return out
}
