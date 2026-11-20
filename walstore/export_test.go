package walstore

// SetBugForTest enables one of the planted bugs used by the
// negative-control canaries and returns a function that restores the
// previous setting.
func SetBugForTest(bug string) func() {
	switch bug {
	case "skip-tail-truncate":
		prev := skipTailTruncate
		skipTailTruncate = true
		return func() { skipTailTruncate = prev }
	case "skip-roll-sync":
		prev := skipRollSync
		skipRollSync = true
		return func() { skipRollSync = prev }
	case "skip-short-repair":
		prev := skipShortRepair
		skipShortRepair = true
		return func() { skipShortRepair = prev }
	case "skip-record-len-check":
		prev := skipRecordLenCheck
		skipRecordLenCheck = true
		return func() { skipRecordLenCheck = prev }
	default:
		panic("walstore: unknown bug " + bug)
	}
}
