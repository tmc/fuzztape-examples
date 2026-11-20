package main

import (
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tmc/fuzztape/corpus"
	"github.com/tmc/fuzztape/stats"
)

func TestParserMachine(t *testing.T) {
	parserMachine.Run(t, 200)
}

func FuzzParser(f *testing.F) {
	corpus.Add(f, "testdata/seeds")
	parserMachine.Fuzz(f)
}

func TestStatsOpFrequency(t *testing.T) {
	wrappedOps, report := stats.Wrap(parserMachine.Ops)
	m := parserMachine
	m.Ops = wrappedOps

	m.Run(t, 500)

	if missing := report.Missing(); len(missing) > 0 {
		t.Fatalf("operations starved during run: %v", missing)
	}
	report.Log(t)
}

// TestAuditSeeds fails on a rotten seed rather than describing one. A
// seed that no longer decodes to a distinct op sequence has stopped
// pulling its weight, and a report nobody reads is how it stays that
// way. Both hand-written seeds and any fuzz corpus under testdata/fuzz
// are audited.
func TestAuditSeeds(t *testing.T) {
	dirs := []string{
		filepath.Join("testdata", "seeds"),
		filepath.Join("testdata", "fuzz", parserMachine.Name),
	}
	for _, dir := range dirs {
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			continue
		}
		for _, finding := range corpus.Audit(t, parserMachine, dir) {
			t.Errorf("seed audit (%s): %v", dir, finding)
		}
	}
}

// TestLibFuzzerParity verifies that parserMachine (go test) and
// FuzzTapeOneInput (libFuzzer) decode identical byte slices into the exact
// same operation sequences — including when parse_buffered's When predicate
// toggles between 4 and 5 enabled ops.
func TestLibFuzzerParity(t *testing.T) {
	var cases [][]byte
	seeds, err := corpus.Seeds(filepath.Join("testdata", "seeds"))
	if err != nil {
		t.Fatalf("reading seeds: %v", err)
	}
	cases = append(cases, seeds...)
	cases = append(cases, nil, []byte{}, []byte{0}, []byte{1, 1, 'F', 2})

	rng := rand.New(rand.NewSource(42))
	for range 200 {
		b := make([]byte, rng.Intn(256))
		rng.Read(b)
		cases = append(cases, b)
	}

	sawWhenEnabled := false
	for i, input := range cases {
		want := parserMachine.Trace(t, input)
		var got []string
		execTape(input, func(msg string) {
			t.Fatalf("case %d: unexpected oracle failure: %s", i, msg)
		}, &got)
		if !slices.Equal(got, want) {
			t.Fatalf("case %d (%x): execTape decoded %v, parserMachine decoded %v", i, input, got, want)
		}
		if slices.Contains(got, "parse_buffered") {
			sawWhenEnabled = true
		}
		runFuzzTapeOneInput(input)
	}
	if !sawWhenEnabled {
		t.Fatal("parity test never exercised parse_buffered")
	}
}

// TestParserBugCanary rebuilds the C parser with its checksum test
// removed and requires both parserMachine.Run (organic discovery without
// seed replay or disk writes) and FuzzTapeOneInput (the libFuzzer entry
// point) to catch the disagreement.
func TestParserBugCanary(t *testing.T) {
	switch os.Getenv("PARSER_BUG_CANARY") {
	case "machine":
		m := parserMachine
		m.Name = ""
		m.Run(t, 200)
		return
	case "libfuzzer":
		rng := rand.New(rand.NewSource(7))
		for range 200 {
			b := make([]byte, 16+rng.Intn(496))
			rng.Read(b)
			runFuzzTapeOneInput(b)
		}
		return
	}

	if testing.Short() {
		t.Skip("rebuilds the C parser")
	}

	tmpDir := t.TempDir()
	bin := filepath.Join(tmpDir, "parser_bug.test")
	build := exec.Command("go", "test", "-c", "-o", bin, ".")
	build.Env = append(os.Environ(), "CGO_CFLAGS="+os.Getenv("CGO_CFLAGS")+" -DPARSER_BUG")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building -DPARSER_BUG test binary: %v\n%s", err, out)
	}

	for _, mode := range []string{"machine", "libfuzzer"} {
		t.Run(mode, func(t *testing.T) {
			cmd := exec.Command(bin, "-test.run=^TestParserBugCanary$")
			cmd.Dir = tmpDir
			cmd.Env = append(os.Environ(), "PARSER_BUG_CANARY="+mode)
			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf("parser built with -DPARSER_BUG passed under %s; the oracle is not watching the checksum\n%s", mode, out)
			}
			if !strings.Contains(string(out), "reference says") {
				t.Fatalf("%s failed, but not with a parser disagreement:\n%s", mode, out)
			}
		})
	}
}
