BUILD := build
ARCHIVE := $(BUILD)/fuzztape.a
HEADER := $(BUILD)/fuzztape.h
FUZZER := $(BUILD)/fuzz-parser
CANARY := $(BUILD)/fuzz-parser-bug

# Prefer a homebrew LLVM clang that ships libFuzzer runtime on Apple toolchains.
BREW_LLVM_PREFIX := $(shell brew --prefix llvm 2>/dev/null)
BREW_LLVM_CLANG := $(BREW_LLVM_PREFIX)/bin/clang
ifeq ($(wildcard $(BREW_LLVM_CLANG)),)
CLANG ?= clang
else
CLANG ?= $(BREW_LLVM_CLANG)
endif
FUZZ_FLAGS ?= -O1 -g -fsanitize=fuzzer,address,undefined

.PHONY: all check fuzz run canary mcdc clean

all: $(FUZZER)

# libfuzzer_carchive excludes parser_cgo.go so fuzztape.a contains no
# uninstrumented copy of c/parser.c.
$(ARCHIVE) $(HEADER): harness.go go.mod c/parser.h | $(BUILD)
	go build -tags=libfuzzer_carchive -buildmode=c-archive -o $(ARCHIVE) .

$(FUZZER): $(ARCHIVE) $(HEADER) c/fuzz_driver.c c/parser.c c/parser.h
	$(CLANG) $(FUZZ_FLAGS) -I$(BUILD) -I. -Ic c/fuzz_driver.c c/parser.c $(ARCHIVE) -o $@

$(BUILD):
	mkdir -p $@

# Compile both halves without requiring libFuzzer's link-time runtime. This is
# useful on Apple toolchains that ship Clang but omit libclang_rt.fuzzer.
check: $(ARCHIVE)
	$(CLANG) -fsyntax-only -I$(BUILD) -I. -Ic c/fuzz_driver.c c/parser.c

# Run a bounded smoke fuzz. Pass FUZZ_ARGS='-max_total_time=60' for a longer run.
fuzz: $(FUZZER)
	$(FUZZER) -runs=1000 $(FUZZ_ARGS)

run: fuzz

# The -DPARSER_BUG canary under libFuzzer itself: c/parser.c built without
# its checksum test must crash the fuzzer within the budget, with the
# oracle's disagreement as the panic. go test checks the same bug through
# Machine.Run and FuzzTapeOneInput; this checks the engine finds it.
$(CANARY): $(ARCHIVE) $(HEADER) c/fuzz_driver.c c/parser.c c/parser.h
	$(CLANG) $(FUZZ_FLAGS) -DPARSER_BUG -I$(BUILD) -I. -Ic c/fuzz_driver.c c/parser.c $(ARCHIVE) -o $@

canary: $(CANARY)
	rm -f $(BUILD)/canary-crash-*
	if $(CANARY) -max_total_time=60 -artifact_prefix=$(BUILD)/canary- >$(BUILD)/canary.log 2>&1; then \
		echo 'canary: libFuzzer did not find the -DPARSER_BUG bug'; exit 1; fi
	grep -m1 'reference says 0' $(BUILD)/canary.log
	grep 'Test unit written' $(BUILD)/canary.log

# MC/DC coverage of c/parser.c over a corpus. DO-178B Level A asks for
# modified condition/decision coverage: every condition in a decision
# shown to independently change the outcome. Clang measures it, but
# only with -fcoverage-mcdc at compile time and -show-mcdc-summary at
# report time; llvm-cov's default report has no MC/DC column, so a run
# without that flag reports branch coverage under another name.
#
# CORPUS defaults to raw binary seeds extracted from testdata/seeds
# (which uses Go's "go test fuzz v1" ASCII format). Point CORPUS at a
# libFuzzer corpus directory to see what fuzzing adds:
#	make mcdc CORPUS=corpus
MCDC := $(BUILD)/mcdc
SEED_CORPUS := $(BUILD)/seeds
CORPUS ?= $(SEED_CORPUS)
CLANG_DIR := $(dir $(CLANG))
LLVM_BIN := $(if $(filter ./,$(CLANG_DIR)),,$(CLANG_DIR))
MCDC_FLAGS := -O1 -g -fsanitize=fuzzer -fprofile-instr-generate -fcoverage-mapping -fcoverage-mcdc

$(SEED_CORPUS): $(wildcard testdata/seeds/*) scripts/extract_seeds.go | $(BUILD)
	rm -rf $@
	go run scripts/extract_seeds.go testdata/seeds $@

$(MCDC): $(ARCHIVE) $(HEADER) c/fuzz_driver.c c/parser.c c/parser.h
	$(CLANG) $(MCDC_FLAGS) -I$(BUILD) -I. -Ic c/fuzz_driver.c c/parser.c $(ARCHIVE) -o $@

mcdc: $(MCDC) $(if $(filter $(SEED_CORPUS),$(CORPUS)),$(SEED_CORPUS))
	rm -f $(BUILD)/mcdc.profraw $(BUILD)/mcdc.profdata
	LLVM_PROFILE_FILE=$(BUILD)/mcdc.profraw $(MCDC) -runs=0 $(CORPUS)
	$(LLVM_BIN)llvm-profdata merge -sparse $(BUILD)/mcdc.profraw -o $(BUILD)/mcdc.profdata
	$(LLVM_BIN)llvm-cov report $(MCDC) -instr-profile=$(BUILD)/mcdc.profdata \
		-show-mcdc-summary c/parser.c
	@echo
	@echo "Per-condition detail (independence pairs):"
	$(LLVM_BIN)llvm-cov show $(MCDC) -instr-profile=$(BUILD)/mcdc.profdata \
		-show-mcdc c/parser.c | grep -E 'MC/DC Decision Region|Condition C[0-9]|C[0-9]+-Pair' || true

clean:
	rm -rf $(BUILD)
