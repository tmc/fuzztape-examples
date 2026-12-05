// Package canarytest runs negative-control canaries for fuzztape machines.
//
// A canary plants a known bug back into a system under test, runs the
// package's fuzztape.Machine in a child process inside a temporary directory
// until it discovers and shrinks a failing input, and then replays that input
// in the parent process through Machine.Exec against both the fixed and buggy
// systems.
package canarytest
