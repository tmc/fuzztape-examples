package ccoverexample

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape-examples/ccoverexample/internal/ccover"
	"github.com/tmc/fuzztape/corpus"
	"github.com/tmc/fuzztape/model"
	"github.com/tmc/fuzztape/repro"
)

// canaryEnabled gates the planted revoked-commit oracle so default
// `go test -fuzz=FuzzMachine` and `go test ./...` run cleanly without
// poisoning testdata/fuzz/FuzzMachine/. The coverage matrix sets
// CCOVER_CANARY=1 in its fuzz arms to arm the C-only bug check.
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

var initPair = model.Init(
	func(t *fuzztape.T) *sutState {
		ccover.ResetMachine()
		return new(sutState)
	},
	func(t *fuzztape.T) *refModel {
		return new(refModel)
	},
)

// stepOp feeds one byte drawn by g to the C target and the reference model
// and fails if their (phase, depth) differ. It is model.Op's comparison,
// built with NewRecordedOp so that Machine.Exec reports each step's byte.
func stepOp(g fuzztape.Gen[byte]) fuzztape.Op[pair] {
	return fuzztape.NewRecordedOp("step", g,
		func(b byte) string { return fmt.Sprint(b) },
		func(t *fuzztape.T, p pair, b byte) {
			if got, want := p.SUT.step(b), p.Model.step(b); got != want {
				t.Fatalf("step(%d) = %+v, model says %+v", b, got, want)
			}
		})
}

// checkRevokedCommit is the C-only oracle: the target must never commit a
// write whose capability was revoked. Only C state can see it.
func checkRevokedCommit(t *fuzztape.T, _ pair) {
	if ccover.RevokedCommit() {
		t.Fatalf("C target committed a privileged write after revocation")
	}
}

// machine is the native fuzz target. Every op is one IntN(1) selector
// followed by one t.Byte() input. IntN(1) is always 0 but still reads its
// byte, and a selector byte of 4 or more also reads eight more, so the
// tape is two bytes per step only while selectors stay in 0..3, as every
// tape in this package does. combined-libfuzzer decodes the same layout.
var machine = fuzztape.Machine[pair]{
	Name: "FuzzMachine",
	Init: initPair,
	Ops:  []fuzztape.Op[pair]{stepOp(func(t *fuzztape.Tape) byte { return t.Byte() })},
	Check: func(t *fuzztape.T, p pair) {
		if canaryEnabled {
			checkRevokedCommit(t, p)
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
	Init:   initPair,
	Ops:    []fuzztape.Op[pair]{stepOp(biasedInput)},
	MaxOps: 8,
}

func FuzzMachine(f *testing.F) {
	// The canary needs five operations: open, authenticate, stage, revoke,
	// commit. The seed opens the transaction only. C feedback must retain
	// the four remaining C-only prefixes before it can reach the canary.
	f.Add([]byte{0, 1})
	machine.Fuzz(f)
}

func TestMachine(t *testing.T) {
	maxPhase := 0
	m := diffMachine
	m.Check = func(t *fuzztape.T, p pair) {
		maxPhase = max(maxPhase, ccover.Phase())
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

func TestReproMatchesRegressionFile(t *testing.T) {
	data := []byte{0, 1, 0, 2, 0, 3, 0, 1, 0, 2}
	r := machine.Exec(data)
	ops := make([]string, len(r.Records))
	for i, rec := range r.Records {
		ops[i] = rec.Name
	}
	want, err := repro.File(repro.Test{
		Package: "ccoverexample",
		Name:    "TestRevokedCommitRegression",
		Machine: "machine",
		Data:    data,
		Ops:     ops,
	})
	if err != nil {
		t.Fatalf("repro.File: %v", err)
	}
	got, err := os.ReadFile("regression_test.go")
	if err != nil {
		t.Fatalf("read regression_test.go: %v", err)
	}
	if string(got) != want {
		t.Fatalf("regression_test.go drifted from repro.File output:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

// TestRevokedCommitCanary replays known tapes for the planted C-only bug
// against the armed oracle. It checks the oracle and the tape layout, not
// discovery: reaching this bug is the coverage matrix's job.
func TestRevokedCommitCanary(t *testing.T) {
	armed := machine
	armed.Check = checkRevokedCommit
	steps := []string{"step(1)", "step(2)", "step(3)", "step(1)", "step(2)"}
	tests := []struct {
		name string
		data []byte
	}{
		// Shared with combined-libfuzzer, whose decoder must agree.
		{"cross-engine", []byte{0, 1, 0, 2, 0, 3, 0, 1, 0, 2}},
		// The input minimized by the historical pinned-toolchain run
		// (EVIDENCE.md): any selector in 0..3 decodes to the one op.
		{"historical", []byte("\x03\x01\x01\x02\x02\x03\x01\x01\x02\x02")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := armed.Exec(tt.data)
			if got := records(r); !slices.Equal(got, steps) {
				t.Errorf("records = %q, want %q", got, steps)
			}
			if f := r.Failure; f == nil || f.Phase != fuzztape.PhaseCheck || f.Op != 4 {
				t.Errorf("failure = %+v, want Check after op 4", f)
			}
			unarmed := machine.Exec(tt.data)
			if unarmed.Failure != nil {
				t.Errorf("unarmed machine failed: %+v", unarmed.Failure)
			}
			if got, want := unarmed.Splits, []int{0, 2, 4, 6, 8, 10}; !slices.Equal(got, want) {
				t.Errorf("splits = %v, want %v", got, want)
			}
		})
	}
}

// TestDifferentialWrongAnswerCanary checks that model.Pair finds a C mutant
// that stalls on the phase-2 transition, starting from random inputs, and
// that shrinking keeps that failure: the last op is the step(3) on which
// the C target and the model disagree. The shrunk sequence usually is
// exactly step(1) step(2) step(3), but shrinking does not always reach it,
// so the test does not require it; see README.md.
func TestDifferentialWrongAnswerCanary(t *testing.T) {
	if os.Getenv("CCOVER_DIFF_CANARY") == "1" {
		runCanary(t, diffMachine)
		return
	}
	r := runMutantCanary(t, "-DCCOVER_PHASE_BUG", "TestDifferentialWrongAnswerCanary", "CCOVER_DIFF_CANARY")
	got := records(r)
	t.Logf("shrunk records: %q", got)
	if len(got) == 0 || got[len(got)-1] != "step(3)" {
		t.Errorf("shrunk records = %q, want them to end in step(3)", got)
	}
	if f := r.Failure; f == nil || f.Phase != fuzztape.PhaseApply || f.Op != len(got)-1 {
		t.Errorf("shrunk failure = %+v, want Apply at the last op", f)
	}
}

// runCanary is the child half of a canary test. Its working directory is
// the parent's t.TempDir, so Run saves the shrunk input there. It replays
// that input with Exec and writes the Result to result.json for the parent.
func runCanary[S any](t *testing.T, m fuzztape.Machine[S]) {
	m.Name = "canary"
	m.Run(t, 2000)
	seeds, err := corpus.Seeds(filepath.Join("testdata", "fuzz", m.Name))
	if err != nil {
		t.Fatalf("read shrunk input: %v", err)
	}
	if len(seeds) != 1 {
		t.Fatalf("Run saved %d inputs, want 1", len(seeds))
	}
	b, err := json.Marshal(m.Exec(seeds[0]))
	if err != nil {
		t.Fatalf("encode result: %v", err)
	}
	if err := os.WriteFile("result.json", b, 0o644); err != nil {
		t.Fatalf("write result: %v", err)
	}
}

// runMutantCanary compiles csource/target.c with cflag, links a fresh test
// binary in a temporary directory, and runs testName there with envVar=1.
// It returns the Result the child's runCanary wrote.
func runMutantCanary(t *testing.T, cflag, testName, envVar string) fuzztape.Result {
	t.Helper()
	pkgDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	tmp := t.TempDir()
	obj := filepath.Join(tmp, "target.o")
	archive := filepath.Join(tmp, "libmutant.a")
	testBin := filepath.Join(tmp, "mutant.test")

	cc := exec.Command("clang", "-c", "-O2", "-fsanitize-coverage=trace-pc-guard", cflag,
		"-I"+filepath.Join(pkgDir, "internal", "ccover"),
		filepath.Join(pkgDir, "csource", "target.c"),
		"-o", obj)
	if out, err := cc.CombinedOutput(); err != nil {
		t.Fatalf("clang %s: %v\n%s", cflag, err, out)
	}
	if out, err := exec.Command("ar", "rcs", archive, obj).CombinedOutput(); err != nil {
		t.Fatalf("ar %s: %v\n%s", archive, err, out)
	}
	ldflags := archive
	if runtime.GOOS == "darwin" {
		ldflags += " -Wl,-no_warn_duplicate_libraries"
	}
	build := exec.Command(filepath.Join(runtime.GOROOT(), "bin", "go"), "test", "-c", "-o", testBin, ".")
	build.Dir = pkgDir
	build.Env = withEnv(os.Environ(), "CGO_LDFLAGS", ldflags, "GOWORK", "off")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go test -c (%s): %v\n%s", cflag, err, out)
	}

	dir := t.TempDir()
	run := exec.Command(testBin, "-test.run=^"+testName+"$")
	run.Dir = dir
	run.Env = withEnv(os.Environ(), envVar, "1")
	out, err := run.CombinedOutput()
	if err == nil {
		t.Fatalf("mutant %s passed; output:\n%s", cflag, out)
	}
	return readResult(t, dir, out)
}

// readResult decodes the result.json that runCanary wrote in dir.
func readResult(t *testing.T, dir string, out []byte) fuzztape.Result {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "result.json"))
	if err != nil {
		t.Fatalf("canary child wrote no result (%v); output:\n%s", err, out)
	}
	var r fuzztape.Result
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatalf("decode result: %v", err)
	}
	return r
}

// records renders r's history as name(args) for each selected op.
func records(r fuzztape.Result) []string {
	var out []string
	for _, rec := range r.Records {
		s := rec.Name
		if rec.Args != "" {
			s += "(" + rec.Args + ")"
		}
		out = append(out, s)
	}
	return out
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
