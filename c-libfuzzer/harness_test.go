package main

import (
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/tmc/fuzztape"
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

// ops renders r's records as name(args), the form the seed table and
// the canary compare against.
func ops(r fuzztape.Result) []string {
	var out []string
	for _, rec := range r.Records {
		out = append(out, fmt.Sprintf("%s(%s)", rec.Name, rec.Args))
	}
	return out
}

// TestSeeds pins what each hand-written seed decodes to. The seeds are
// tapes, not packets: each byte is a selector or generator draw, so a
// change to the op table, a generator's draw order, or fuzztape's
// decoding silently changes what a seed tests. This test is where that
// shows up.
func TestSeeds(t *testing.T) {
	tests := []struct {
		file string
		want []string
	}{
		// Selector 3 is IntN(4)'s case 3, the largest power of two
		// below 4: op 2 of the four enabled ops. Then a v1 packet,
		// and a v2 packet with flags 3 whose payload byte 0x05 the
		// version-2 Bool draw forces to 0xa5, so the checksum takes
		// the 0x5a xor.
		{"packets", []string{"parse_packet(460101006868)", "parse_packet(46020103a5ff)"}},
		// Selector 2 is op 3, parse_corrupt; field 1 bumps the
		// checksum of an empty v1 packet. This is the input the
		// -DPARSER_BUG parser wrongly accepts.
		{"corrupt-checksum", []string{"parse_corrupt(4601000001)"}},
		// Field 2 is IntN(5)'s case 2, n-1 = 4: a payload byte the
		// flags forbid, with the checksum repaired. Then field 0, the
		// magic. corpus.Audit compares op names, not arguments, so a
		// one-op seed here would duplicate corrupt-checksum.
		{"corrupt-payload-magic", []string{"parse_corrupt(46010100ffff)", "parse_corrupt(6601000000)"}},
		// Bytes(32) draws its length through IntN's uniform case
		// (selector 4, then a little-endian uint64 mod 33 = 5), and
		// parse_buffered, enabled once the buffer is non-empty, is
		// selected the same way (uint64 mod 5 = 2).
		{"append-then-parse", []string{"append_raw(4601000000)", "parse_buffered()"}},
	}
	files, err := filepath.Glob(filepath.Join("testdata", "seeds", "*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != len(tests) {
		t.Errorf("testdata/seeds has %d files, table has %d", len(files), len(tests))
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			data, err := corpus.ReadFile(filepath.Join("testdata", "seeds", tt.file))
			if err != nil {
				t.Fatal(err)
			}
			r := parserMachine.Exec(data)
			if r.Failure != nil {
				t.Fatalf("seed fails: %s", r.Failure.Message)
			}
			if got := ops(r); !slices.Equal(got, tt.want) {
				t.Errorf("decodes to %v, want %v", got, tt.want)
			}
		})
	}
}

// TestFuzzTapeOneInput checks that the libFuzzer entry point accepts what
// parserMachine accepts.
func TestFuzzTapeOneInput(t *testing.T) {
	seeds, err := corpus.Seeds(filepath.Join("testdata", "seeds"))
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range append(seeds, nil, []byte{0}, []byte{1, 1, 'F', 2}) {
		if v := testOneInput(input); v != nil {
			t.Errorf("FuzzTapeOneInput(%x) panicked: %v", input, v)
		}
	}
}

// testOneInput calls the libFuzzer entry point and returns what it
// panicked with, or nil.
func testOneInput(input []byte) (v any) {
	defer func() { v = recover() }()
	callFuzzTapeOneInput(input)
	return nil
}

// minimalOps is the minimal sequence that exposes the -DPARSER_BUG
// parser: an empty v1 packet whose checksum is 1 instead of 0. Its
// shortest tape, 0201, is seed corrupt-checksum.
var minimalOps = []string{"parse_corrupt(4601000001)"}

// TestParserBugCanary rebuilds the C parser with -DPARSER_BUG, which
// drops its checksum test, and requires that:
//
//   - parserMachine.Run finds the bug from random tapes, with no seeds
//     and no corpus writes, and shrinks it;
//   - the shrunk tape, replayed with Machine.Exec against the buggy
//     parser, fails in its last op, a parse_corrupt of a packet whose
//     only defect is its checksum, and FuzzTapeOneInput panics with
//     the same message;
//   - the same tape passes against the correct parser.
//
// The random subtest uses a fresh Run seed each time and does not
// require minimalOps: Run's shrinker reaches it from most seeds but not
// all, and the rest keep a few extra reset or append_raw ops. The seed1
// subtest pins -fuzztape.seed=1, the run README.md quotes, and requires
// minimalOps exactly.
func TestParserBugCanary(t *testing.T) {
	switch os.Getenv("PARSER_BUG_CANARY") {
	case "run":
		m := parserMachine
		m.Name = ""
		m.Run(t, 200)
		return
	case "replay":
		data, err := hex.DecodeString(os.Getenv("PARSER_BUG_TAPE"))
		if err != nil {
			t.Fatal(err)
		}
		r := checkBuggy(t, data)
		if os.Getenv("PARSER_BUG_MINIMAL") != "" && !slices.Equal(ops(r), minimalOps) {
			t.Fatalf("%x decodes to %v, want %v", data, ops(r), minimalOps)
		}
		return
	}
	if testing.Short() {
		t.Skip("rebuilds the C parser")
	}

	bin := filepath.Join(t.TempDir(), "parser_bug.test")
	build := exec.Command("go", "test", "-c", "-o", bin, ".")
	build.Env = append(os.Environ(), "CGO_CFLAGS="+os.Getenv("CGO_CFLAGS")+" -DPARSER_BUG")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build with -DPARSER_BUG: %v\n%s", err, out)
	}
	child := func(args []string, env ...string) ([]byte, error) {
		cmd := exec.Command(bin, append([]string{"-test.run=^TestParserBugCanary$", "-test.v"}, args...)...)
		cmd.Env = append(os.Environ(), env...)
		return cmd.CombinedOutput()
	}

	tests := []struct {
		name    string
		args    []string
		minimal string
	}{
		{"random", nil, ""},
		{"seed1", []string{"-fuzztape.seed=1"}, "1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := child(tt.args, "PARSER_BUG_CANARY=run")
			if err == nil {
				t.Fatalf("Run passed against the -DPARSER_BUG parser; the oracle is not watching the checksum\n%s", out)
			}
			m := regexp.MustCompile(`shrunk failing input to \d+ bytes: ([0-9a-f]+)`).FindSubmatch(out)
			if m == nil {
				t.Fatalf("Run failed without shrinking:\n%s", out)
			}
			tape := string(m[1])
			data, err := hex.DecodeString(tape)
			if err != nil {
				t.Fatal(err)
			}

			out, err = child(nil, "PARSER_BUG_CANARY=replay", "PARSER_BUG_TAPE="+tape, "PARSER_BUG_MINIMAL="+tt.minimal)
			if err != nil {
				t.Fatalf("shrunk tape %s: %v\n%s", tape, err, out)
			}

			if f := parserMachine.Exec(data).Failure; f != nil {
				t.Fatalf("shrunk tape %s fails the correct parser: %s", tape, f.Message)
			}
			t.Logf("shrunk tape %s", tape)
		})
	}
}

// checkBuggy runs in the -DPARSER_BUG test binary, asserts how the
// shrunk tape fails there, and returns the result.
func checkBuggy(t *testing.T, data []byte) fuzztape.Result {
	r := parserMachine.Exec(data)
	f := r.Failure
	if f == nil {
		t.Fatalf("%x passes against the -DPARSER_BUG parser", data)
	}
	if f.Phase != fuzztape.Apply || f.Op != len(r.Records)-1 {
		t.Fatalf("failure = %+v, want the apply phase of the last of %d ops", f, len(r.Records))
	}
	last := r.Records[f.Op]
	if last.Name != "parse_corrupt" {
		t.Fatalf("failing op = %s, want parse_corrupt", last.Name)
	}
	pkt, err := hex.DecodeString(last.Args)
	if err != nil {
		t.Fatal(err)
	}
	fixed := slices.Clone(pkt)
	fixed[len(fixed)-1] = checksum(fixed)
	if reference(pkt) != 0 || reference(fixed) == 0 {
		t.Fatalf("packet %x: want one rejected only for its checksum", pkt)
	}
	if v := testOneInput(data); v != f.Message {
		t.Fatalf("FuzzTapeOneInput panicked with %v, want %q", v, f.Message)
	}
	t.Logf("%x: %v: %s", data, ops(r), f.Message)
	return r
}

// Example shows a seed's decoded meaning: the op and the packet it parsed.
func Example() {
	r := parserMachine.Exec([]byte{2, 1})
	fmt.Println(ops(r), r.Failure == nil)
	// Output:
	// [parse_corrupt(4601000001)] true
}
