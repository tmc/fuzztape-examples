BUILD := build
ARCHIVE := $(BUILD)/fuzztape.a
HEADER := $(BUILD)/fuzztape.h
FUZZER := $(BUILD)/fuzz-parser

# Prefer a homebrew LLVM clang that ships libFuzzer runtime on Apple toolchains.
BREW_LLVM_PREFIX := $(shell brew --prefix llvm 2>/dev/null)
BREW_LLVM_CLANG := $(BREW_LLVM_PREFIX)/bin/clang
ifeq ($(wildcard $(BREW_LLVM_CLANG)),)
CLANG ?= clang
else
CLANG ?= $(BREW_LLVM_CLANG)
endif
FUZZ_FLAGS ?= -O1 -g -fsanitize=fuzzer,address,undefined

.PHONY: all check fuzz run mcdc clean

all: $(FUZZER)

$(ARCHIVE) $(HEADER): harness.go parser.h | $(BUILD)
	go build -buildmode=c-archive -o $(ARCHIVE) .

$(FUZZER): $(ARCHIVE) $(HEADER) c/fuzz_driver.c parser.c parser.h
	$(CLANG) $(FUZZ_FLAGS) -I$(BUILD) -I. c/fuzz_driver.c parser.c $(ARCHIVE) -o $@

$(BUILD):
	mkdir -p $@

# Compile both halves without requiring libFuzzer's link-time runtime. This is
# useful on Apple toolchains that ship Clang but omit libclang_rt.fuzzer.
check: $(ARCHIVE)
	$(CLANG) -fsyntax-only -I$(BUILD) -I. c/fuzz_driver.c parser.c

# Run a bounded smoke fuzz. Pass FUZZ_ARGS='-max_total_time=60' for a longer run.
fuzz: $(FUZZER)
	$(FUZZER) -runs=1000 $(FUZZ_ARGS)

run: fuzz

# MC/DC coverage of parser.c over a corpus. DO-178B Level A asks for
# modified condition/decision coverage: every condition in a decision
# shown to independently change the outcome. Clang measures it, but
# only with -fcoverage-mcdc at compile time and --show-mcdc-summary at
# report time; llvm-cov's default report has no MC/DC column, so a run
# without that flag reports branch coverage under another name.
#
# CORPUS defaults to the checked-in seeds. Point it at a libFuzzer
# corpus directory to see what fuzzing adds:
#	make mcdc CORPUS=corpus
MCDC := $(BUILD)/mcdc
CORPUS ?= testdata/seeds
LLVM_BIN := $(if $(BREW_LLVM_PREFIX),$(BREW_LLVM_PREFIX)/bin/,)
MCDC_FLAGS := -O1 -g -fsanitize=fuzzer -fprofile-instr-generate -fcoverage-mapping -fcoverage-mcdc

$(MCDC): $(ARCHIVE) $(HEADER) c/fuzz_driver.c parser.c parser.h
	$(CLANG) $(MCDC_FLAGS) -I$(BUILD) -I. c/fuzz_driver.c parser.c $(ARCHIVE) -o $@

mcdc: $(MCDC)
	rm -f $(BUILD)/mcdc.profraw $(BUILD)/mcdc.profdata
	LLVM_PROFILE_FILE=$(BUILD)/mcdc.profraw $(MCDC) -runs=0 $(CORPUS)
	$(LLVM_BIN)llvm-profdata merge -sparse $(BUILD)/mcdc.profraw -o $(BUILD)/mcdc.profdata
	$(LLVM_BIN)llvm-cov report $(MCDC) -instr-profile=$(BUILD)/mcdc.profdata \
		-show-mcdc-summary parser.c
	@echo
	@echo "Per-condition detail (independence pairs):"
	$(LLVM_BIN)llvm-cov show $(MCDC) -instr-profile=$(BUILD)/mcdc.profdata \
		-show-mcdc parser.c | grep -E '^ *[0-9]+\||Pair' | grep -i pair || true

clean:
	rm -rf $(BUILD)
