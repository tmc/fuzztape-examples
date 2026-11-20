#include "parser.h"

// parser_parse reads a deliberately small packet format:
//
//	magic | version | payload length | flags | payload | checksum
//
// Building with -DPARSER_BUG drops the checksum test, which is the
// planted bug TestParserBugCanary requires the oracle to find.
//
// It has several ordinary parser branches for libFuzzer's sanitizer coverage
// to find. It accepts malformed packets and never retains data from Go.
int
parser_parse(const uint8_t *data, size_t size)
{
	uint8_t version, length, flags, sum;
	size_t i;

	if (size < 5)
		return 0;
	if (data[0] != 'F')
		return 0;

	version = data[1];
	if (version != 1 && version != 2)
		return 0;
	length = data[2];
	flags = data[3];
	if ((size_t)length + 5 != size)
		return 0;

	sum = 0;
	for (i = 0; i < length; i++) {
		uint8_t b = data[4 + i];

		sum += b;
		if (flags & 1) {
			if (b == 0)
				return 0;
		} else if (b == 0xff) {
			return 0;
		}
		if (version == 2 && (b & 0xf0) == 0xa0)
			sum ^= 0x5a;
	}
#ifndef PARSER_BUG
	if (sum != data[size - 1])
		return 0;
#endif

	return flags & 2 ? 2 : 1;
}
