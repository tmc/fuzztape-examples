#ifndef FUZZTAPE_SWIFTCOVER_RECORDER_H
#define FUZZTAPE_SWIFTCOVER_RECORDER_H

#include <stddef.h>
#include <stdint.h>

enum { fuzztape_cov_buckets = 256 };

void fuzztape_cov_reset(void);
void fuzztape_cov_snapshot(uint8_t *dst, size_t n);
size_t fuzztape_cov_guard_count(void);
size_t fuzztape_cov_occupied(void);

#endif
