package walstore_test

import (
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape-examples/internal/canarytest"
	"github.com/tmc/fuzztape-examples/walstore"
	"github.com/tmc/fuzztape/corpus"
	"github.com/tmc/fuzztape/repro"
)

// TestCorpusAudit checks that every committed seed still decodes to a
// distinct, non-empty op sequence, and that each still means what this
// package says it means: the op sequence it decodes to, that it fails
// with its bug planted, and that it passes without.
//
// A seed is bytes, and what bytes decode to changes with the machine
// and with fuzztape's decoder (v0.3.0 changed T.IntN), so a seed that
// silently stopped reproducing its bug would go on passing. Pinning
// the sequence and the failure is what notices.
func TestCorpusAudit(t *testing.T) {
	if findings := corpus.Audit(t, storeMachine, "testdata/fuzz/FuzzStore"); len(findings) > 0 {
		t.Errorf("FuzzStore corpus audit findings: %v", findings)
	}
	if findings := corpus.Audit(t, faultMachine(), "testdata/fuzz/FuzzFaultStore"); len(findings) > 0 {
		t.Errorf("FuzzFaultStore corpus audit findings: %v", findings)
	}

	tests := []struct {
		file  string
		exec  func(*testing.T, []byte) fuzztape.Result
		ops   []string
		bug   string
		phase fuzztape.Phase
		at    int // index of the op the failure is reported at
	}{
		{
			// Bug 1: the put after the crash lands behind the torn
			// record's remains, and the reopen after it loses it.
			file:  "testdata/fuzz/FuzzStore/corpus-cd50428ab55ad029",
			exec:  func(t *testing.T, data []byte) fuzztape.Result { return canarytest.Exec(t, storeMachine, data) },
			ops:   []string{"put", "crash", "get", "reopen", "put", "reopen", "delete"},
			bug:   "skip-tail-truncate",
			phase: fuzztape.PhaseCheck,
			at:    5,
		},
		{
			// Bug 2: the short write's partial record stays in the
			// log, and the reopen loses the put after it.
			file:  "testdata/fuzz/FuzzFaultStore/corpus-d43e68412edd883d",
			exec:  func(t *testing.T, data []byte) fuzztape.Result { return canarytest.Exec(t, faultMachine(), data) },
			ops:   []string{"short_write", "delete", "put", "reopen"},
			bug:   "skip-short-repair",
			phase: fuzztape.PhaseCheck,
			at:    3,
		},
	}
	for _, tt := range tests {
		t.Run(filepath.Base(tt.file), func(t *testing.T) {
			data := readSeed(t, tt.file)
			res := tt.exec(t, data)
			if got := canarytest.OpNames(res); !slices.Equal(got, tt.ops) {
				t.Errorf("decodes to %v, want %v", got, tt.ops)
			}
			if f := res.Failure; f != nil {
				t.Errorf("fails on the fixed store: %s: %s", f.Phase, f.Message)
			}

			restore := walstore.SetBugForTest(tt.bug)
			f := tt.exec(t, data).Failure
			restore()
			if f == nil {
				t.Fatalf("passes with %s planted", tt.bug)
			}
			if f.Phase != tt.phase || f.Op != tt.at {
				t.Errorf("with %s planted, fails in %s at op %d, want %s at op %d: %s",
					tt.bug, f.Phase, f.Op, tt.phase, tt.at, f.Message)
			}
		})
	}
}

// readSeed reads one committed corpus file.
func readSeed(t *testing.T, file string) []byte {
	t.Helper()
	data, err := corpus.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// TestRepro generates a standalone regression test from FuzzStore's
// seed via fuzztape/repro (Source, File, WriteFile), verifies its AST,
// formatting, and op comments, and compiles and runs the generated file
// in a temporary directory.
func TestRepro(t *testing.T) {
	seed := firstSeed(t, "testdata/fuzz/FuzzStore")
	ops := canarytest.OpNames(canarytest.Exec(t, storeMachine, seed))
	if len(ops) == 0 {
		t.Fatal("seed decoded to no ops")
	}

	rt := repro.Test{
		Package: "walstore_test",
		Name:    "TestBug1Repro",
		Machine: "storeMachine",
		Data:    seed,
		Ops:     ops,
	}

	snippet, err := repro.Source(rt)
	if err != nil {
		t.Fatalf("repro.Source: %v", err)
	}
	if !strings.Contains(snippet, "func TestBug1Repro(t *testing.T)") ||
		!strings.Contains(snippet, "storeMachine.Replay(t, data)") {
		t.Fatalf("unexpected repro.Source output:\n%s", snippet)
	}

	src, err := repro.File(rt)
	if err != nil {
		t.Fatalf("repro.File: %v", err)
	}
	if _, err := parser.ParseFile(token.NewFileSet(), "repro_test.go", src, parser.ParseComments|parser.AllErrors); err != nil {
		t.Fatalf("repro.File source does not parse: %v\n%s", err, src)
	}
	formatted, err := format.Source([]byte(src))
	if err != nil {
		t.Fatalf("format.Source: %v", err)
	}
	if string(formatted) != src {
		t.Errorf("repro.File output is not gofmt-canonical")
	}
	for _, op := range ops {
		if !strings.Contains(src, "//\t"+op) {
			t.Errorf("repro.File output missing op comment %q:\n%s", op, src)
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
	ftOut, err := exec.Command(goTool, "list", "-m", "-f", "{{.Dir}}", "github.com/tmc/fuzztape").Output()
	if err != nil {
		t.Fatalf("locate fuzztape module: %v", err)
	}
	// A workspace module has no version. Both requirements are local
	// replacements, so use a placeholder version for each.
	ftDir := strings.TrimSpace(string(ftOut))

	dir := t.TempDir()
	goMod := "module repro\n\ngo 1.26\n\n" +
		"require (\n" +
		"\tgithub.com/tmc/fuzztape-examples v0.0.0\n" +
		"\tgithub.com/tmc/fuzztape v0.0.0\n" +
		")\n\n" +
		"replace (\n" +
		"\tgithub.com/tmc/fuzztape-examples => " + strconv.Quote(modRoot) + "\n" +
		"\tgithub.com/tmc/fuzztape => " + strconv.Quote(ftDir) + "\n" +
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
	if err := repro.WriteFile(filepath.Join(dir, "repro_test.go"), rt); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(goTool, "test", "-run=^TestBug1Repro$", "-v", ".")
	cmd.Dir = dir
	cmd.Env = append(slices.Clone(os.Environ()), "GOFLAGS=-mod=mod", "GOPROXY=off", "GOWORK=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated repro test failed to compile/pass: %v\n%s", err, out)
	}
}
