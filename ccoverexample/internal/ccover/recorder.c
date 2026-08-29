#include "bridge.h"

#include <string.h>

static uint8_t counters[fuzztape_cov_buckets];
static uint32_t guards;

__attribute__((no_sanitize("coverage")))
void __sanitizer_cov_trace_pc_guard_init(uint32_t *start, uint32_t *stop) {
	if (start == stop || *start) return;
	for (uint32_t *p = start; p < stop; p++) *p = ++guards;
}

// Guard IDs are assigned sequentially from 1 by the init callback above, so
// masking indexes the counters directly and collides only once a build has
// more than fuzztape_cov_buckets guards. Hashing the ID first would only add
// collisions at these sizes.
__attribute__((no_sanitize("coverage")))
void __sanitizer_cov_trace_pc_guard(uint32_t *guard) {
	uint32_t id = *guard;
	if (!id) return;
	uint8_t *p = &counters[id & (fuzztape_cov_buckets - 1)];
	*p = *p == 255 ? 1 : *p + 1;
}

__attribute__((no_sanitize("coverage")))
void fuzztape_cov_reset(void) { memset(counters, 0, sizeof counters); }

__attribute__((no_sanitize("coverage")))
void fuzztape_cov_snapshot(uint8_t *dst, size_t n) {
	if (n != sizeof counters) return;
	memcpy(dst, counters, sizeof counters);
}

__attribute__((no_sanitize("coverage")))
size_t fuzztape_cov_guard_count(void) { return guards; }

__attribute__((no_sanitize("coverage")))
size_t fuzztape_cov_occupied(void) {
	size_t n = 0;
	for (size_t i = 0; i < sizeof counters; i++) n += counters[i] != 0;
	return n;
}
