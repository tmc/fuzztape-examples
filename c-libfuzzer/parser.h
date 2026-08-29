#ifndef FUZZTAPE_C_PARSER_H
#define FUZZTAPE_C_PARSER_H

#include <stddef.h>
#include <stdint.h>

int parser_parse(const uint8_t *data, size_t size);

#endif
