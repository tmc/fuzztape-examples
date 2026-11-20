#include "machine.h"

// An ordinary synchronous C state machine. It neither knows about Go nor
// about the fuzzer; the only instrumentation comes from compiling this file
// with -fsanitize=fuzzer.
//
// Reaching the bug takes the exact transition sequence 1, 2, 3, 1, 2. The
// intermediate states exist only in this file, so a fuzzer that cannot see
// C branch coverage has no signal to retain the prefixes.
//
// Building with -DCOMBINED_DISABLE_REVOKED_COMMIT disables the planted bug
// for the negative-control check in replay_test.go.
static unsigned phase;
static unsigned revoked_commit;

void machine_reset(void) {
	phase = 0;
	revoked_commit = 0;
}

void machine_step(uint8_t input) {
	if (phase == 0 && input == 1) {
		phase = 1; // open
	} else if (phase == 1 && input == 2) {
		phase = 2; // authenticate
	} else if (phase == 2 && input == 3) {
		phase = 3; // stage a privileged write
	} else if (phase == 3 && input == 1) {
		phase = 4; // capability revoked after staging
#ifndef COMBINED_DISABLE_REVOKED_COMMIT
	} else if (phase == 4 && input == 2) {
		// BUG: commit accepts the write after its capability was revoked.
		revoked_commit = 1;
#endif
	} else if (input == 0) {
		phase = 0;
	}
}

int machine_phase(void) { return (int)phase; }

int machine_revoked_commit(void) { return (int)revoked_commit; }
