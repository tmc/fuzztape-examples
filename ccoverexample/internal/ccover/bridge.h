#ifndef FUZZTAPE_CCOVER_BRIDGE_H
#define FUZZTAPE_CCOVER_BRIDGE_H

#include <stddef.h>
#include <stdint.h>

enum { fuzztape_cov_buckets = 256 };

void fuzztape_cov_reset(void);
void fuzztape_cov_snapshot(uint8_t *dst, size_t n);
size_t fuzztape_cov_guard_count(void);
size_t fuzztape_cov_occupied(void);
void ccover_machine_reset(void);
void ccover_machine_step(uint8_t input);
int ccover_machine_depth(void);
int ccover_machine_phase(void);
int ccover_machine_revoked_commit(void);

#endif
