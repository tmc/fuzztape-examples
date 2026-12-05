package canarytest

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/corpus"
)

// GuardChildDir fails t if testdata/fuzz/<corpusName> already exists in the
// current working directory, preventing a canary child from writing a shrunk
// seed into a package's committed corpus.
func GuardChildDir(t *testing.T, env, corpusName string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join("testdata", "fuzz", corpusName)); err == nil {
		t.Fatalf("%s is set in the package directory; run the canary child in a scratch directory", env)
	}
}

// Discover reruns testName in a child process whose working directory is a
// fresh t.TempDir, with env=value set in the environment and extraArgs passed
// to the test binary. It requires the child to fail with exit status 1 and
// write exactly one corpus file under testdata/fuzz/<corpusName>, and returns
// that file's decoded bytes.
func Discover(t *testing.T, env, value, testName, corpusName string, extraArgs ...string) []byte {
	t.Helper()
	dir := t.TempDir()
	args := append([]string{"-test.run=^" + testName + "$"}, extraArgs...)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, os.Args[0], args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env+"="+value)
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("canary child %s (%s=%s) timed out: %v\n%s", testName, env, value, ctx.Err(), out)
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("canary child %s (%s=%s): got %v, want test failure exit 1\n%s", testName, env, value, err, out)
	}

	var files []string
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, path)
			files = append(files, filepath.ToSlash(rel))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	wantPrefix := "testdata/fuzz/" + corpusName + "/"
	if len(files) != 1 || !strings.HasPrefix(files[0], wantPrefix) {
		t.Fatalf("canary child wrote %v, want one seed under %s\n%s", files, wantPrefix, out)
	}
	data, err := corpus.ReadFile(filepath.Join(dir, filepath.FromSlash(files[0])))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// Exec runs m.Exec(data), wrapping it in a testing/synctest bubble when
// m.Bubble is set.
func Exec[S any](t *testing.T, m fuzztape.Machine[S], data []byte) fuzztape.Result {
	t.Helper()
	if !m.Bubble {
		return m.Exec(data)
	}
	var r fuzztape.Result
	synctest.Test(t, func(*testing.T) { r = m.Exec(data) })
	return r
}

// CheckDual replays data against fixed (requiring it to pass) and mutant
// (requiring it to fail). If phases is non-empty, the mutant's failure phase
// must be one of phases. It returns the mutant's Result.
func CheckDual[S any](t *testing.T, fixed, mutant fuzztape.Machine[S], data []byte, phases ...fuzztape.Phase) fuzztape.Result {
	t.Helper()
	if r := Exec(t, fixed, data); r.Failure != nil {
		t.Fatalf("fixed machine failed %v in %s: %s", OpNames(r), r.Failure.Phase, r.Failure.Message)
	}
	r := Exec(t, mutant, data)
	if r.Failure == nil {
		t.Fatalf("mutant passed %v", OpNames(r))
	}
	if len(phases) > 0 && !slices.Contains(phases, r.Failure.Phase) {
		t.Fatalf("mutant failure phase = %s, want one of %v: %s", r.Failure.Phase, phases, r.Failure.Message)
	}
	return r
}

// OpNames returns the names of the recorded operations in r, in order.
func OpNames(r fuzztape.Result) []string {
	names := make([]string, len(r.Records))
	for i, rec := range r.Records {
		names[i] = rec.Name
	}
	return names
}

// HasShape reports whether ops contains shape as a subsequence, where each
// element of shape is a "|"-separated set of allowed op names. If matchLast is
// true, the final element of shape must match the final element of ops.
func HasShape(ops, shape []string, matchLast bool) bool {
	if len(shape) == 0 {
		return true
	}
	matches := func(op, set string) bool {
		return slices.Contains(strings.Split(set, "|"), op)
	}
	if matchLast {
		if len(ops) == 0 || !matches(ops[len(ops)-1], shape[len(shape)-1]) {
			return false
		}
		ops, shape = ops[:len(ops)-1], shape[:len(shape)-1]
	}
	i := 0
	for _, op := range ops {
		if i < len(shape) && matches(op, shape[i]) {
			i++
		}
	}
	return i == len(shape)
}
