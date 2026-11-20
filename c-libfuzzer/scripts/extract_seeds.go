//go:build ignore

// Command extract_seeds decodes Go fuzz corpus files ("go test fuzz v1")
// from srcDir into raw binary tape files in dstDir so libFuzzer can
// replay them directly.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/tmc/fuzztape/corpus"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintf(os.Stderr, "usage: extract_seeds <src-dir> <dst-dir>\n")
		os.Exit(2)
	}
	srcDir, dstDir := os.Args[1], os.Args[2]
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "extract_seeds: %v\n", err)
		os.Exit(1)
	}
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "extract_seeds: %v\n", err)
		os.Exit(1)
	}
	count := 0
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		srcPath := filepath.Join(srcDir, e.Name())
		data, err := corpus.ReadFile(srcPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "extract_seeds: %v\n", err)
			os.Exit(1)
		}
		dstPath := filepath.Join(dstDir, e.Name())
		if err := os.WriteFile(dstPath, data, 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "extract_seeds: %v\n", err)
			os.Exit(1)
		}
		count++
	}
	if count == 0 {
		fmt.Fprintf(os.Stderr, "extract_seeds: no seed files found in %s\n", srcDir)
		os.Exit(1)
	}
}
