#ifndef COMBINED_LIBFUZZER_MACHINE_H
#define COMBINED_LIBFUZZER_MACHINE_H

#include <stdint.h>

void machine_reset(void);
void machine_step(uint8_t input);
int machine_phase(void);
int machine_revoked_commit(void);

#endif
