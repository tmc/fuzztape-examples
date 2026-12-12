// Package fullstackshop implements a small full-stack checkout application
// (Go HTTP backend, embedded JavaScript frontend, and optional C promo-code
// kernel) with three planted bugs for browser-spec, browser-coverage, and
// cross-language coverage-minimization examples.
//
// The default [Server] (zero [Options]) has no planted bugs. Enable
// [Options.BugDeepUI], [Options.BugBackendDoubleCharge], or
// [Options.BugCDiscountOverflow] to test browser, backend, or foreign-code
// property harnesses against known failures.
package fullstackshop
