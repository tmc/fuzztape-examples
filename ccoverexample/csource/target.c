#include "bridge.h"

// This target is deliberately an ordinary synchronous C state machine. Its
// source neither knows about Go nor calls back into it.
static unsigned phase;
static unsigned depth;
static unsigned revoked_commit;

void ccover_machine_reset(void) {
	phase = 0;
	depth = 0;
	revoked_commit = 0;
}

void ccover_machine_step(uint8_t input) {
	if (phase == 0 && input == 1) {
		phase = 1;
	} else if (phase == 1 && input == 2) {
		phase = 2;
	} else if (phase == 2 && input == 3) {
		depth = 3;
		phase = 3;
	} else if (phase == 3 && input == 1) {
		phase = 4; // capability revoked after staging a privileged write
#ifndef CCOVER_DISABLE_REVOKED_COMMIT
	} else if (phase == 4 && input == 2) {
		// BUG: commit accepts the write after its capability was revoked.
		revoked_commit = 1;
#endif
	} else if (input == 0) {
		phase = 0;
	}
}

int ccover_machine_depth(void) { return (int)depth; }

// ccover_machine_phase reads the current state. It is an observation point
// for reporting only. Deliberately no high-water mark is kept inside the
// machine: that would add a branch to the stepped path, and so an extra
// instrumented edge correlated with progress, which would hand the fuzzer
// feedback that the experiment is meant to measure.
int ccover_machine_phase(void) { return (int)phase; }

int ccover_machine_revoked_commit(void) { return (int)revoked_commit; }

#define CCOVER_MAX_HANDLES 16
static uint32_t active_handles[CCOVER_MAX_HANDLES];
static int num_handles;

void ccover_handles_reset(void) {
	num_handles = 0;
}

uint32_t ccover_handle_acquire(uint8_t flags) {
	if (num_handles >= CCOVER_MAX_HANDLES)
		return 0;
	uint32_t id = (uint32_t)(num_handles + 1);
	active_handles[num_handles++] = id;
	return id;
}

int ccover_handle_release(uint32_t id) {
	for (int i = 0; i < num_handles; i++) {
		if (active_handles[i] == id) {
			active_handles[i] = active_handles[--num_handles];
			return 0;
		}
	}
	return -1;
}

int ccover_active_handles(void) {
	return num_handles;
}
