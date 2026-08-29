#include <stddef.h>
#include <stdint.h>

#include "fuzztape.h"

// LLVMFuzzerTestOneInput is libFuzzer's entry point. The C parser is linked
// into this executable with sanitizer coverage, while the Go archive exports
// the fuzztape-driven state machine.
int
LLVMFuzzerTestOneInput(const uint8_t *data, size_t size)
{
	return FuzzTapeOneInput((uint8_t *)data, size);
}
