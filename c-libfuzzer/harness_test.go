package main

import (
	"path/filepath"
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

func TestAuditSeeds(t *testing.T) {
	seedsDir := filepath.Join("testdata", "seeds")
	findings := corpus.Audit(t, parserMachine, seedsDir)
	for _, finding := range findings {
		t.Logf("audit finding: %v", finding)
	}
}
