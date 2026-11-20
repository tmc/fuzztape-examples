BUILD := build
ARCHIVE := $(BUILD)/harness.a
FUZZER := $(BUILD)/fuzz-machine
CONTROL := $(BUILD)/fuzz-machine-control

# Prefer a homebrew LLVM clang: Apple's Xcode clang ships without libFuzzer's
# link-time runtime (libclang_rt.fuzzer_osx.a).
BREW_LLVM_PREFIX := $(shell brew --prefix llvm 2>/dev/null)
BREW_LLVM_CLANG := $(BREW_LLVM_PREFIX)/bin/clang
ifeq ($(wildcard $(BREW_LLVM_CLANG)),)
CLANG ?= clang
else
CLANG ?= $(BREW_LLVM_CLANG)
endif
FUZZ_FLAGS ?= -O1 -g -fsanitize=fuzzer

# -gcflags=all=-d=libfuzzer makes the Go compiler emit libFuzzer-compatible
# counters; -tags=libfuzzer compiles the runtime's hook implementations that
# the instrumented code calls. libfuzzer_carchive excludes machine_cgo.go so
# harness.a contains no uninstrumented copy of c/machine.c.
GO_LIBFUZZER_FLAGS := -tags=libfuzzer,libfuzzer_carchive -gcflags=all=-d=libfuzzer

.PHONY: all check verify fuzz control clean

all: $(FUZZER)

$(ARCHIVE): harness.go go.mod c/machine.h | $(BUILD)
	go build $(GO_LIBFUZZER_FLAGS) -buildmode=c-archive -o $(ARCHIVE) .

$(FUZZER): $(ARCHIVE) c/machine.c c/machine.h
	$(CLANG) $(FUZZ_FLAGS) -Ic c/machine.c $(ARCHIVE) -o $@

$(BUILD):
	mkdir -p $@

# Compile both halves without requiring libFuzzer's link-time runtime.
check: $(ARCHIVE)
	$(CLANG) -fsyntax-only -Ic c/machine.c

# Confirm combined coverage is active: both the C module and the Go module
# must register 8-bit counter regions with libFuzzer at startup.
verify: $(FUZZER)
	output=$$($(FUZZER) -runs=0 2>&1) || { printf '%s\n' "$$output"; exit 1; }; \
	printf '%s\n' "$$output" | grep 'Loaded 2 modules'

# Fuzz until the planted bug is found or the budget expires. Finding the bug
# makes libFuzzer exit non-zero and write crash-* under build/; that failure
# is this example succeeding.
fuzz: $(FUZZER)
	$(FUZZER) -max_total_time=60 -artifact_prefix=$(BUILD)/ $(FUZZ_ARGS)

# The control: the same harness with c/machine.c compiled without
# -fsanitize=fuzzer, so libFuzzer sees only Go coverage. It is expected to
# run out its budget without a crash.
$(BUILD)/machine-control.o: c/machine.c c/machine.h | $(BUILD)
	$(CLANG) -O1 -g -c -Ic c/machine.c -o $@

$(CONTROL): $(ARCHIVE) $(BUILD)/machine-control.o
	$(CLANG) -fsanitize=fuzzer $(BUILD)/machine-control.o $(ARCHIVE) -o $@

control: $(CONTROL)
	$(CONTROL) -max_total_time=60 -artifact_prefix=$(BUILD)/control- $(FUZZ_ARGS)

clean:
	rm -rf $(BUILD)
