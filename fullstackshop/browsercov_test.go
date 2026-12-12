//go:build browserexp

package fullstackshop_test

import "testing"

// TestShopBrowserCoverageABSkeleton is the wiring point for work/exp-browsercov:
//
//  1. Frontend JS coverage via CDP Profiler.takePreciseCoverage after each op.
//  2. Backend Go coverage via -cover / GOCOVERDIR snapshots per op.
//  3. Foreign C promo kernel coverage (c/promo.c via -fsanitize-coverage=trace-pc-guard).
//
// Once work/exp-browsercov commits its coverage & minimization APIs, this test
// runs an honest coverage-guided vs unguided A/B on Options{BugDeepUI: true}
// and minimizes the covering corpus into testdata/minimized/*.txtar.
func TestShopBrowserCoverageABSkeleton(t *testing.T) {
	t.Skip("waiting for work/exp-browsercov APIs (CDP JS + GOCOVERDIR + greedy txtar minimization)")
}
