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

.PHONY: all check fuzz run clean

all: $(FUZZER)

$(ARCHIVE) $(HEADER): harness.go c/parser.h | $(BUILD)
	go build -buildmode=c-archive -o $(ARCHIVE) .

$(FUZZER): $(ARCHIVE) $(HEADER) c/fuzz_driver.c c/parser.c c/parser.h
	$(CLANG) $(FUZZ_FLAGS) -I$(BUILD) -Ic c/fuzz_driver.c c/parser.c $(ARCHIVE) -o $@

$(BUILD):
	mkdir -p $@

# Compile both halves without requiring libFuzzer's link-time runtime. This is
# useful on Apple toolchains that ship Clang but omit libclang_rt.fuzzer.
check: $(ARCHIVE)
	$(CLANG) -fsyntax-only -I$(BUILD) -Ic c/fuzz_driver.c c/parser.c

# Run a bounded smoke fuzz. Pass FUZZ_ARGS='-max_total_time=60' for a longer run.
fuzz: $(FUZZER)
	$(FUZZER) -runs=1000 $(FUZZ_ARGS)

run: fuzz

clean:
	rm -rf $(BUILD)
