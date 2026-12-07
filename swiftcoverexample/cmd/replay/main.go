//go:build darwin

// Command replay runs hex-encoded bytes through Swift and flushes source coverage.
package main

import (
	"encoding/hex"
	"fmt"
	"os"

	"github.com/tmc/fuzztape-examples/swiftcoverexample/internal/swiftcover"
)

func run(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: replay hex-bytes")
	}
	input, err := hex.DecodeString(args[0])
	if err != nil {
		return fmt.Errorf("decode input: %w", err)
	}
	swiftcover.Reset()
	for _, b := range input {
		swiftcover.Step(b)
	}
	if err := swiftcover.WriteProfile(); err != nil {
		return err
	}
	fmt.Printf("phase=%d\n", swiftcover.Phase())
	return nil
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
