package walstore_test

import (
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tmc/fuzztape/corpus"
	"github.com/tmc/fuzztape/trace"
)

// TestCorpusAudit checks that every committed seed under testdata/fuzz
// still decodes cleanly to a distinct, non-empty op sequence, and that
// FuzzStore's Bug 1 seed still exercises the put / crash / put / reopen
// sequence it documents.
func TestCorpusAudit(t *testing.T) {
	storeSeeds, err := corpus.Seeds("testdata/fuzz/FuzzStore")
	if err != nil {
		t.Fatal(err)
	}
	if len(storeSeeds) == 0 {
		t.Fatal("testdata/fuzz/FuzzStore holds no seeds")
	}
	if findings := corpus.Audit(t, storeMachine, "testdata/fuzz/FuzzStore"); len(findings) > 0 {
		t.Errorf("FuzzStore corpus audit findings: %v", findings)
	}

	// Verify at least one FuzzStore seed still exercises put + crash +
	// reopen (Bug 1's shape) so op-index shifts cannot silently rot it.
	hasBug1Shape := false
	for _, s := range storeSeeds {
		ops := opNames(storeMachine.Trace(t, s))
		if hasSubsequence(ops, "put", "crash", "put", "reopen") ||
			hasSubsequence(ops, "put", "crash", "put", "crash") {
			hasBug1Shape = true
			break
		}
	}
	if !hasBug1Shape {
		t.Errorf("no FuzzStore seed exercises Bug 1 sequence (put -> crash -> put -> reopen/crash)")
	}

	faultSeeds, err := corpus.Seeds("testdata/fuzz/FuzzFaultStore")
	if err != nil {
		t.Fatal(err)
	}
	if len(faultSeeds) == 0 {
		t.Fatal("testdata/fuzz/FuzzFaultStore holds no seeds")
	}
	if findings := corpus.Audit(t, faultMachine(), "testdata/fuzz/FuzzFaultStore"); len(findings) > 0 {
		t.Errorf("FuzzFaultStore corpus audit findings: %v", findings)
	}
}

func hasSubsequence(ops []string, want ...string) bool {
	i := 0
	for _, op := range ops {
		if op == want[i] {
			i++
			if i == len(want) {
				return true
			}
		}
	}
	return false
}

// TestTraceRepro generates a standalone regression test from FuzzStore's
// seed via fuzztape/trace, verifies its AST, formatting, and op comments,
// and compiles and runs the generated file in a temporary directory.
func TestTraceRepro(t *testing.T) {
	seed := firstSeed(t, "testdata/fuzz/FuzzStore")
	ops := storeMachine.Trace(t, seed)
	if len(ops) == 0 {
		t.Fatal("seed decoded to no ops")
	}

	repro := trace.Repro("TestBug1Repro", "storeMachine", seed, ops)
	if !strings.Contains(repro, "func TestBug1Repro(t *testing.T)") ||
		!strings.Contains(repro, "storeMachine.Replay(t, data)") {
		t.Fatalf("unexpected trace.Repro output:\n%s", repro)
	}

	src := trace.File("walstore_test", "TestBug1Repro", "storeMachine", seed, ops)
	if _, err := parser.ParseFile(token.NewFileSet(), "repro_test.go", src, parser.ParseComments|parser.AllErrors); err != nil {
		t.Fatalf("trace.File source does not parse: %v\n%s", err, src)
	}
	formatted, err := format.Source([]byte(src))
	if err != nil {
		t.Fatalf("format.Source: %v", err)
	}
	if string(formatted) != src {
		t.Errorf("trace.File output is not gofmt-canonical")
	}
	for _, op := range ops {
		if !strings.Contains(src, "//\t"+op) {
			t.Errorf("trace.File output missing op comment %q:\n%s", op, src)
		}
	}

	if testing.Short() {
		return
	}
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go tool not in PATH")
	}

	// Build and run the generated test against machine_test.go in an
	// isolated temporary module using local module paths (no network).
	modRoot, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	ftDirOut, err := exec.Command(goTool, "list", "-m", "-f", "{{.Dir}}", "github.com/tmc/fuzztape").Output()
	if err != nil {
		t.Fatalf("locate fuzztape module: %v", err)
	}
	ftDir := strings.TrimSpace(string(ftDirOut))

	dir := t.TempDir()
	goMod := "module repro\n\ngo 1.26\n\n" +
		"require (\n" +
		"\tgithub.com/tmc/ftusageexample v0.0.0\n" +
		"\tgithub.com/tmc/fuzztape v0.2.0\n" +
		")\n\n" +
		"replace (\n" +
		"\tgithub.com/tmc/ftusageexample => " + modRoot + "\n" +
		"\tgithub.com/tmc/fuzztape => " + ftDir + "\n" +
		")\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	machineSrc, err := os.ReadFile("machine_test.go")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "machine_test.go"), machineSrc, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := trace.Write(filepath.Join(dir, "repro_test.go"), "walstore_test", "TestBug1Repro", "storeMachine", seed, ops); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(goTool, "test", "-run=^TestBug1Repro$", "-v", ".")
	cmd.Dir = dir
	cmd.Env = append(slices.Clone(os.Environ()), "GOFLAGS=-mod=mod", "GOPROXY=off", "GOWORK=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated repro test failed to compile/pass: %v\n%s", err, out)
	}
}
