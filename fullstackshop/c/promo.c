/* C promo-code kernel mirroring EvalPromo for cross-language extcoverage
 * (-fsanitize-coverage=trace-pc-guard) examples. */

#include <ctype.h>
#include <string.h>

int promo_discount_cents(int subtotal_cents, const char *code, int bug_overflow) {
    if (subtotal_cents <= 0 || code == NULL) {
        return 0;
    }
    while (*code && isspace((unsigned char)*code)) {
        code++;
    }
    if (strncasecmp(code, "SAVE10", 6) == 0 && code[6] == '\0') {
        return subtotal_cents / 10;
    }
    if (strncasecmp(code, "VIP50", 5) == 0 && code[5] == '\0') {
        int d = subtotal_cents / 2;
        return d > 5000 ? 5000 : d;
    }
    if (strncasecmp(code, "STACK", 5) == 0) {
        if (bug_overflow && subtotal_cents >= 10000) {
            /* Planted bug: stacked discount exceeds subtotal. */
            return subtotal_cents + 500;
        }
        int d = subtotal_cents / 4;
        return d > 3000 ? 3000 : d;
    }
    return 0;
}
