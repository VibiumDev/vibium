# Windows: use Git Bash as shell so Unix commands (cp, rm, mkdir, etc.) work
ifeq ($(OS),Windows_NT)
  SHELL := C:/PROGRA~1/Git/usr/bin/bash.exe
  .SHELLFLAGS := -c
  EXE := .exe
  PYTHON := python
  VENV_ACTIVATE := .venv/Scripts/activate
  PYTHON_PLATFORM_PKG := vibium_win32_x64
else
  EXE :=
  PYTHON := python3
  VENV_ACTIVATE := .venv/bin/activate
  UNAME_S := $(shell uname -s)
  UNAME_M := $(shell uname -m)
  ifeq ($(UNAME_S),Darwin)
    ifeq ($(UNAME_M),arm64)
      PYTHON_PLATFORM_PKG := vibium_darwin_arm64
    else
      PYTHON_PLATFORM_PKG := vibium_darwin_x64
    endif
  else
    ifeq ($(UNAME_M),aarch64)
      PYTHON_PLATFORM_PKG := vibium_linux_arm64
    else
      PYTHON_PLATFORM_PKG := vibium_linux_x64
    endif
  endif
endif

.PHONY: all build build-go build-js embeds build-go-all package package-js package-python install-browser install-firefox install-engine deps clean clean-go clean-js clean-npm-packages clean-python-packages clean-packages clean-cache clean-all serve test test-core test-checkrun test-core-suites test-checkrun-suites test-go test-cli test-cli-shared test-js test-js-async test-js-sync test-js-process test-js-engine test-mcp test-daemon test-python test-python-engine python-venv test-browser-modes test-firefox test-firefox-core test-firefox-capabilities test-engine test-java test-java-engine check-api-drift test-capability-audit test-check test-run test-speech test-cleanup mtlshim vm-fast-launch-note double-tap get-version set-version build-java package-java verify-staged-java clean-java jshell help

# Version from VERSION file
# Note: GnuWin32 Make 3.81 runs $(shell) via CreateProcess, not SHELL,
# so 'cat' must be on PATH (add Git's usr/bin — see docs/contributing/local-dev-setup-x86-windows.md)
VERSION := $(shell cat VERSION)
# Allow V= as shorthand for VERSION=
ifdef V
  override VERSION := $(V)
endif

# Per-group test timeout in seconds (override: make test TEST_TIMEOUT=300).
# This is the outer wrapper for a whole phase (test-cli, test-js, etc.) and
# only fires when something has gone catastrophically wrong. A healthy
# sequential test-js phase is ~6-10 minutes because Chrome launch is ~16s
# per file on macOS (see clients/javascript/src/clicker/process.ts). For
# faster iteration bump JS_PARALLEL (see DEFAULT_PARALLEL) to use more cores.
TEST_TIMEOUT ?= 600
TIMEOUT_CMD := node scripts/timeout.mjs $(TEST_TIMEOUT)
# Same watchdog for recipes that cd out of the repo root (pytest, gradlew).
# Empty on Windows: timeout.mjs spawns via cmd.exe, which can't run ./gradlew.
ifeq ($(OS),Windows_NT)
  TIMEOUT_CMD_ABS :=
else
  TIMEOUT_CMD_ABS := node $(CURDIR)/scripts/timeout.mjs $(TEST_TIMEOUT)
endif

# Node test runner flags: per-test timeout + force exit on dangling handles.
# The slowest healthy test today is ~20s (websocket "monitoring survives
# page navigation"). 30s gives headroom while making a hung test surface
# in 30s instead of 2 minutes — so a flake takes ~30s × N_stuck_tests to
# trip the phase wrapper instead of ~120s × N.
# --test-timeout is per test, not per file. That was reversed on Node 20,
# which CI used to work around with a file-scale override; both are gone.
NODE_TEST_TIMEOUT ?= 30000
TEST_FLAGS := --test-timeout=$(NODE_TEST_TIMEOUT) --test-force-exit
# Firefox cold startup allows two 60s attempts. Keep this focused override
# above that retry budget without weakening the ordinary per-test watchdog.
FIREFOX_TEST_TIMEOUT ?= 180000

# Browser used by test targets that support engine selection. The ordinary
# full test run remains Chrome-first; Firefox has a focused test target.
ENGINE ?= chrome

# Browser-driving CLI tests are discovered from a physical cross-engine root.
# Per-test capability markers decide whether the selected engine runs or skips.
CLI_ENGINE_TESTS := $(wildcard tests/cli/engine/*.test.js)
# JS cross-engine tests use the same discovery so a new engine/ file cannot
# run in one job but silently miss another. Chrome-only files stay explicit.
JS_ASYNC_ENGINE_TESTS := $(wildcard tests/js/async/engine/*.test.js)
JS_SYNC_ENGINE_TESTS := $(wildcard tests/js/sync/engine/*.test.js)

# node --test prints the capability summary once per test process (one per
# file). Each Node target collects per-process counts in its own file here and
# prints a single roll-up afterwards.
CAP_SUMMARY_DIR := $(CURDIR)/tests/.capability-summary

# Default target
all: build

# Build everything (Go + JS + Java)
build: build-go build-js build-java

# The files go:embed'ed into cmd/clicker that live elsewhere in the repo:
# skills/ and config/ are the sources of truth, so the copies are gitignored
# and exist only after this target runs. Anything that compiles the clicker
# module (go build / go test / go vet) must run this first, or a fresh
# checkout fails with "pattern AI_ENV_TEMPLATE: no matching files found"
# (the Version Bump bump-firefox job hit exactly that).
embeds:
	cp skills/browser/SKILL.md clicker/cmd/clicker/SKILL.md
	cp skills/check/SKILL.md clicker/cmd/clicker/CHECK_SKILL.md
	cp skills/phone/SKILL.md clicker/cmd/clicker/PHONE_SKILL.md
	cp config/ai.env clicker/cmd/clicker/AI_ENV_TEMPLATE
	cp config/cloud-browser.env clicker/cmd/clicker/CLOUD_ENV_TEMPLATE

# Build vibium binary
build-go: deps embeds
	cd clicker && go build -trimpath -ldflags="-X main.version=$(VERSION) -X github.com/vibium/clicker/internal/api.Version=$(VERSION)" -o bin/vibium$(EXE) ./cmd/clicker
	@# The npm wrapper runs this build, not a published one, even for a version npm doesn't have yet.
	@platform=$$(node -p "require('os').platform()+'-'+(require('os').arch()==='x64'?'x64':'arm64')"); \
	pkg=$$(node -p "const p=require('path');try{p.relative('.',p.dirname(require.resolve('@vibium/$$platform/package.json',{paths:[p.resolve('packages/vibium')]}))).split(p.sep).join('/')}catch(e){''}"); \
	if [ -z "$$pkg" ]; then \
		pkg="packages/vibium/node_modules/@vibium/$$platform"; \
		mkdir -p "$$pkg" && cp "packages/$$platform/package.json" "$$pkg/package.json"; \
	fi; \
	mkdir -p "$$pkg/bin" && \
	cp clicker/bin/vibium$(EXE) "$$pkg/bin/vibium$(EXE).new" && \
	mv -f "$$pkg/bin/vibium$(EXE).new" "$$pkg/bin/vibium$(EXE)"

# Build JS client
build-js: deps
	cd clients/javascript && npm run build

# Cross-compile vibium for all platforms (static binaries)
# Output: clicker/bin/vibium-{os}-{arch}[.exe]
build-go-all: embeds
	@echo "Cross-compiling vibium for all platforms..."
	cd clicker && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w -X main.version=$(VERSION) -X github.com/vibium/clicker/internal/api.Version=$(VERSION)" -o bin/vibium-linux-amd64 ./cmd/clicker
	cd clicker && CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w -X main.version=$(VERSION) -X github.com/vibium/clicker/internal/api.Version=$(VERSION)" -o bin/vibium-linux-arm64 ./cmd/clicker
	cd clicker && CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -trimpath -ldflags="-s -w -X main.version=$(VERSION) -X github.com/vibium/clicker/internal/api.Version=$(VERSION)" -o bin/vibium-darwin-amd64 ./cmd/clicker
	cd clicker && CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags="-s -w -X main.version=$(VERSION) -X github.com/vibium/clicker/internal/api.Version=$(VERSION)" -o bin/vibium-darwin-arm64 ./cmd/clicker
	cd clicker && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w -X main.version=$(VERSION) -X github.com/vibium/clicker/internal/api.Version=$(VERSION)" -o bin/vibium-windows-amd64.exe ./cmd/clicker
	@echo "Done. Built binaries:"
	@ls -lh clicker/bin/vibium-*

# Build all packages (npm + Python)
package: package-js package-python

# Build all npm packages for publishing
package-js: build-go-all build-js
	@echo "Copying binaries to platform packages..."
	mkdir -p packages/linux-x64/bin packages/linux-arm64/bin packages/darwin-x64/bin packages/darwin-arm64/bin packages/win32-x64/bin
	cp clicker/bin/vibium-linux-amd64 packages/linux-x64/bin/vibium
	cp clicker/bin/vibium-linux-arm64 packages/linux-arm64/bin/vibium
	cp clicker/bin/vibium-darwin-amd64 packages/darwin-x64/bin/vibium
	cp clicker/bin/vibium-darwin-arm64 packages/darwin-arm64/bin/vibium
	cp clicker/bin/vibium-windows-amd64.exe packages/win32-x64/bin/vibium.exe
	@echo "Copying LICENSE and NOTICE to npm packages..."
	@for pkg in packages/linux-x64 packages/linux-arm64 packages/darwin-x64 packages/darwin-arm64 packages/win32-x64 packages/vibium clients/javascript; do \
		cp LICENSE NOTICE "$$pkg/"; \
	done
	@echo "Building main vibium package..."
	mkdir -p packages/vibium/dist
	cp -r clients/javascript/dist/* packages/vibium/dist/
	@echo "All npm packages ready for publishing!"

# Build all Python packages (wheels)
package-python: build-go-all
	@echo "Copying binaries to Python platform packages..."
	mkdir -p packages/python/vibium_linux_x64/src/vibium_linux_x64/bin packages/python/vibium_linux_arm64/src/vibium_linux_arm64/bin packages/python/vibium_darwin_x64/src/vibium_darwin_x64/bin packages/python/vibium_darwin_arm64/src/vibium_darwin_arm64/bin packages/python/vibium_win32_x64/src/vibium_win32_x64/bin
	cp clicker/bin/vibium-linux-amd64 packages/python/vibium_linux_x64/src/vibium_linux_x64/bin/vibium
	cp clicker/bin/vibium-linux-arm64 packages/python/vibium_linux_arm64/src/vibium_linux_arm64/bin/vibium
	cp clicker/bin/vibium-darwin-amd64 packages/python/vibium_darwin_x64/src/vibium_darwin_x64/bin/vibium
	cp clicker/bin/vibium-darwin-arm64 packages/python/vibium_darwin_arm64/src/vibium_darwin_arm64/bin/vibium
	cp clicker/bin/vibium-windows-amd64.exe packages/python/vibium_win32_x64/src/vibium_win32_x64/bin/vibium.exe
	@echo "Copying LICENSE and NOTICE to Python packages..."
	@for pkg in packages/python/vibium_linux_x64 packages/python/vibium_linux_arm64 packages/python/vibium_darwin_x64 packages/python/vibium_darwin_arm64 packages/python/vibium_win32_x64 clients/python; do \
		cp LICENSE NOTICE "$$pkg/"; \
	done
	@echo "Building Python wheels..."
	@$(PICK_PYTHON); \
		if [ -d .venv-publish ] && ! .venv-publish/bin/python -c "$(PY_FLOOR_CHECK)" 2>/dev/null; then \
			echo "ERROR: .venv-publish uses $$(.venv-publish/bin/python --version 2>&1); the Python client needs $(PY_FLOOR)+." >&2; \
			echo "  Rebuild it: $${py:-python3} -m venv --clear .venv-publish" >&2; \
			exit 1; \
		fi; \
		if [ ! -d .venv-publish ]; then \
			if [ -z "$$py" ]; then \
				echo "ERROR: the Python wheels need Python $(PY_FLOOR)+, but $(PYTHON) is $$($(PYTHON) --version 2>&1)." >&2; \
				echo "  Or name one: make package PYTHON=/path/to/python3" >&2; \
				exit 1; \
			fi; \
			echo "Creating .venv-publish with $$py..."; \
			"$$py" -m venv .venv-publish; \
		fi; \
		.venv-publish/bin/python -m twine --version >/dev/null 2>&1 || .venv-publish/bin/pip install -q twine
	@. .venv-publish/bin/activate && \
		cd packages/python/vibium_darwin_arm64 && pip wheel . -w dist --no-deps && \
		cd ../vibium_darwin_x64 && pip wheel . -w dist --no-deps && \
		cd ../vibium_linux_x64 && pip wheel . -w dist --no-deps && \
		cd ../vibium_linux_arm64 && pip wheel . -w dist --no-deps && \
		cd ../vibium_win32_x64 && pip wheel . -w dist --no-deps && \
		cd ../../../clients/python && pip wheel . -w dist --no-deps
	@echo "Done. Python wheels:"
	@ls -lh packages/python/*/dist/*.whl clients/python/dist/*.whl 2>/dev/null || true

# Install Chrome for Testing (required for tests)
install-browser: build-go
	./clicker/bin/vibium$(EXE) install

# Install Firefox (optional locally — the Firefox tests self-skip without it).
# CI runs this so those tests actually execute. Channel comes from
# VIBIUM_ENGINE_CHANNEL; unset means release, which carries video since 154.
install-firefox: build-go
	./clicker/bin/vibium$(EXE) install --engine firefox

ifeq ($(ENGINE),firefox)
install-engine: install-firefox
else
install-engine: install-browser
endif

# Install npm dependencies (skip if node_modules exists)
deps:
	@if [ ! -d "node_modules" ]; then npm install; fi

# Start the proxy server
# Empty is not "disabled" (only 0/false/no/off are), so this undoes the
# suite-wide opt-out below for the one target that runs the binary for real.
serve: export VIBIUM_LOAD_AI_ENV :=
serve: build-go
	./clicker/bin/vibium$(EXE) serve

# Build everything and run all tests: make test
# test-go runs first: it needs no browser and finishes in seconds, so a
# broken unit test fails before ~18 minutes of browser suites.
# test-js-sync runs OUTSIDE the parallel group on every platform. Each of
# test-js-async/sync/python/java fans out to *_PARALLEL headless Chromes, and
# running all of them at once over-subscribes the machine (~14 concurrent
# browsers on a 12-core box), pushing cold Chrome launches past the client's
# ready timeout and cascading into cancellations. Keeping test-js-sync separate
# caps the peak; the *_PARALLEL defaults are tuned conservatively for the same
# reason. Bump *_PARALLEL on machines with more cores/memory.
#
# SUITE_PARALLEL caps how many suites the middle phase runs at once. The
# desktop default of 1 runs suites one at a time (peak Chromes = the
# *_PARALLEL fan-out of a single suite) so a dev machine stays usable;
# CI overrides to 4 (see .github/workflows/test.yml).
#
# Do not raise this default to match CI. At 4, the fan-outs multiply --
# on a 12-core box JS_PARALLEL and PY_PARALLEL are 6 each, so the middle
# phase peaks near 15 concurrent Chromes and beachballs the machine (#230).
#
# test-browser-modes runs in its own serial phase because its tests open
# visible Chrome windows (headed coverage is intentional — that's what
# humans use). Inside the parallel fan-out those windows pop up all at
# once, steal focus, and can beachball the macOS window manager, timing
# out unrelated suites.
#
# test-daemon also runs serially: its tests start and stop the one shared
# daemon at a fixed socket path, so any suite that auto-starts a daemon
# alongside them would fight over it.
SUITE_PARALLEL ?= 1

# Per-suite browser fan-out, derived from core count: half the cores, floor 3.
# A 12-core dev box gets 6; CI's 4-vCPU runner stays at the long-standing 3.
# Measured here at 12 cores: 3 -> 335s, 6 -> 268s, 8 -> 259s. 8 is only 9s
# better than 6 but runs ~20 concurrent Chromes, near the oversubscription
# that used to wedge the suite, so the default stops at half.
ifeq ($(OS),Windows_NT)
DEFAULT_PARALLEL := 3
else
DEFAULT_PARALLEL := $(shell n=$$(getconf _NPROCESSORS_ONLN 2>/dev/null || echo 4); n=$$((n / 2)); [ $$n -lt 3 ] && n=3; echo $$n)
endif

# macOS VM guests with a dead virtual GPU pay ~15s per Chrome launch, which is
# most of a local `make test`. A Metal shim skips it.
#
# This is decided by probing THIS machine, not by detecting a VM: a guest with
# working GPU passthrough must not be shimmed, because the shim hides the GPU
# rather than speeding it up. The probe costs ~15s once, then is cached for the
# machine, so every checkout and worktree on it gets the shim. Each sub-make
# probes again, so a GPU that dies mid-run turns the shim on for later suites.
# Override with VM_FAST_LAUNCH=1 or =0.
# See docs/how-to-guides/slow-chrome-launch-in-macos-vm.md
MTLSHIM := $(CURDIR)/clicker/bin/mtlshim.dylib
MTLVERDICT := $(HOME)/Library/Caches/vibium/mtl-verdict
MTLVERDICT_LEGACY := $(CURDIR)/clicker/bin/.mtl-verdict

ifeq ($(UNAME_S),Darwin)
ifeq ($(origin VM_FAST_LAUNCH),undefined)
VM_FAST_LAUNCH := $(shell $(CURDIR)/scripts/mtl-verdict.sh $(MTLVERDICT) $(MTLVERDICT_LEGACY))
endif
endif

ifeq ($(VM_FAST_LAUNCH),1)
ifeq ($(UNAME_S),Darwin)
FAST_LAUNCH_DEP := mtlshim
export VIBIUM_VM_FAST_LAUNCH := $(MTLSHIM)
endif
endif

mtlshim: $(MTLSHIM)

$(MTLSHIM): scripts/mtlshim.m
	@mkdir -p $(dir $(MTLSHIM))
	clang -fno-objc-arc -dynamiclib -framework Metal -framework Foundation \
		-o $(MTLSHIM) scripts/mtlshim.m

# Every target that launches Chrome builds vibium, so the shim rides on build-go.
build-go: $(FAST_LAUNCH_DEP)

ifeq ($(UNAME_S),Darwin)
test test-core test-checkrun test-tail: vm-fast-launch-note
endif

vm-fast-launch-note:
ifeq ($(UNAME_S),Darwin)
	@if [ -n "$(filter command line environment,$(origin VM_FAST_LAUNCH))" ]; then \
		echo "VM fast launch: $(if $(filter 1,$(VM_FAST_LAUNCH)),on,off) (set by VM_FAST_LAUNCH)"; \
	elif [ "$(VM_FAST_LAUNCH)" = "1" ]; then \
		echo "VM fast launch: on (this machine has shown the dead-GPU stall; VM_FAST_LAUNCH=0 turns it off)"; \
	else \
		echo "VM fast launch: off (Metal answered quickly)"; \
	fi
endif

# The suite must see the same AI configuration CI does: none. Without this a
# developer who has run `vibium setup` has a ~/.config/vibium/ai.env, and the
# binary fills every empty VIBIUM_AI_* the tests set from it, so their provider
# and reasoning effort reach runs the fixtures configured differently.
export VIBIUM_LOAD_AI_ENV := 0

# The full suite. CI runs the three shards below on separate runners to keep
# wall time down (#513); locally this is still everything.
test: build install-browser
	@START_TIME=$$(date +%s); \
	"$(MAKE)" test-core-suites && \
	"$(MAKE)" test-tail-suites && \
	"$(MAKE)" test-checkrun-suites; \
	EXIT=$$?; \
	"$(MAKE)" test-cleanup; \
	END_TIME=$$(date +%s); \
	ELAPSED=$$((END_TIME - START_TIME)); \
	MINS=$$((ELAPSED / 60)); \
	SECS=$$((ELAPSED % 60)); \
	echo ""; \
	if [ $$EXIT -eq 0 ]; then \
		echo "--- All tests passed in $${MINS}m$${SECS}s ---"; \
	else \
		echo "--- Tests failed after $${MINS}m$${SECS}s ---"; \
		exit $$EXIT; \
	fi

# CI shard entry points (#513). Each carries the same build prerequisites as
# `test`, so a shard runs standalone on a fresh runner.
test-core: build install-browser
	@"$(MAKE)" test-core-suites; \
	EXIT=$$?; \
	"$(MAKE)" test-cleanup; \
	exit $$EXIT

test-checkrun: build install-browser
	@"$(MAKE)" test-checkrun-suites; \
	EXIT=$$?; \
	"$(MAKE)" test-cleanup; \
	exit $$EXIT

test-tail: build install-browser
	@"$(MAKE)" test-tail-suites; \
	EXIT=$$?; \
	"$(MAKE)" test-cleanup; \
	exit $$EXIT

# The suite chains. Internal: `test`, `test-core`, `test-tail` and
# `test-checkrun` wrap these with build deps and cleanup; the splits exist so
# shards can run on their own runners. The tail suites are serial by nature
# (headed windows, the shared daemon socket), so they gain nothing from the
# core job's parallel phase and ride on the shorter checks runner instead,
# which balances the two legs' wall time.
test-core-suites:
	@"$(MAKE)" check-api-drift && \
	"$(MAKE)" test-go && \
	"$(MAKE)" test-cli test-cleanup && \
	"$(MAKE)" test-js-process test-cleanup && \
	"$(MAKE)" -j $(SUITE_PARALLEL) test-js-async test-mcp test-python test-java && \
	"$(MAKE)" test-cleanup

test-tail-suites:
	@"$(MAKE)" test-browser-modes test-cleanup && \
	"$(MAKE)" test-firefox test-cleanup && \
	"$(MAKE)" test-daemon test-cleanup && \
	"$(MAKE)" test-js-sync

test-checkrun-suites:
	@"$(MAKE)" test-check && \
	"$(MAKE)" test-run && \
	"$(MAKE)" test-speech

# Kill any browser/driver processes left over from tests.
# The bracketed characters stop Linux pkill from SIGKILLing the recipe's
# own shell, whose command line contains the pattern.
test-cleanup:
	@$(CURDIR)/clicker/bin/vibium$(EXE) daemon stop 2>/dev/null || true
	@pkill -9 -f 'Chrome for [T]esting' 2>/dev/null || true
	@pkill -9 -f 'chrome-for-testin[g]' 2>/dev/null || true
	@pkill -9 -f 'chromedrive[r]' 2>/dev/null || true
	@pkill -9 -f '[v]ibium/firefox' 2>/dev/null || true
	@pkill -9 -f 'sync-test-server.j[s]' 2>/dev/null || true

# Run Go unit tests (no browser, no daemon — seconds, so run them first)
test-go: embeds
	@echo "--- Go Unit Tests ---"
	cd clicker && go test ./...

# Run CLI tests (tests the vibium binary directly)
# Process tests run separately with --test-concurrency=1 to avoid interference
test-cli: build-go
	@echo "--- CLI Tests (no daemon) ---"
	$(TIMEOUT_CMD) node --test $(TEST_FLAGS) --test-concurrency=1 tests/cli/help-flags.test.js tests/cli/ready.test.js tests/cli/is-installed.test.js tests/cli/json-output.test.js tests/cli/json-contract.test.js tests/cli/packaging.test.js tests/cli/release-versioning.test.js tests/cli/wrapper.test.js tests/speech/speech.test.js
	@"$(MAKE)" test-cli-shared ENGINE=$(ENGINE)
	@echo "--- CLI Process Tests (sequential) ---"
	$(TIMEOUT_CMD) node --test $(TEST_FLAGS) --test-concurrency=1 tests/cli/process.test.js tests/cli/dead-browser.test.js tests/cli/start-json.test.js tests/speech/browser.test.js

test-cli-shared: build-go
	@echo "--- CLI Shared Tests ($(ENGINE)) ---"
	@$(CURDIR)/clicker/bin/vibium$(EXE) daemon stop 2>/dev/null || true
	@VIBIUM_ENGINE=$(ENGINE) $(CURDIR)/clicker/bin/vibium$(EXE) daemon start --headless
	@mkdir -p $(CAP_SUMMARY_DIR) && rm -f $(CAP_SUMMARY_DIR)/cli-$(ENGINE).ndjson
	VIBIUM_ENGINE=$(ENGINE) VIBIUM_CAPABILITY_SUMMARY_FILE=$(CAP_SUMMARY_DIR)/cli-$(ENGINE).ndjson \
		$(TIMEOUT_CMD) node --test $(TEST_FLAGS) --test-concurrency=1 $(CLI_ENGINE_TESTS); \
	EXIT=$$?; \
	node scripts/report-capability-summary.mjs $(CAP_SUMMARY_DIR)/cli-$(ENGINE).ndjson; \
	exit $$EXIT
	@$(CURDIR)/clicker/bin/vibium$(EXE) daemon stop 2>/dev/null || true

# Broad Firefox core coverage through the CLI, kept separate from the focused
# installer/channel/video-recording tests in test-firefox.
test-firefox-core: build-go install-firefox
	@"$(MAKE)" test-cli-shared ENGINE=firefox; \
	EXIT=$$?; \
	"$(MAKE)" test-cleanup; \
	exit $$EXIT

# Run JS library tests
# Each test file owns its own browser (top-level before/after), so files are
# independent and safe to run in parallel. JS_PARALLEL controls the fan-out.
# (Previously sequential because
# we suspected parallel-induced flakes; root cause was a cross-process Chrome
# temp-dir cleanup race in clicker/internal/browser/launcher.go, now fixed.)
# Process tests stay sequential because they assert on Chrome process lifecycle.
#
# The async/sync/process subgroups are also exposed as separate make targets
# (test-js-async, test-js-sync, test-js-process) so `make test` can run the
# parallel-safe groups concurrently with test-mcp/test-python/test-java via
# `$(MAKE) -j 5`. The process group must run alone because it asserts on
# Chrome PID baselines.
JS_PARALLEL ?= $(DEFAULT_PARALLEL)

test-js-async: build-go
	@echo "--- JS Async Tests (parallel x$(JS_PARALLEL)) ---"
	@mkdir -p $(CAP_SUMMARY_DIR) && rm -f $(CAP_SUMMARY_DIR)/js-async-$(ENGINE).ndjson
	VIBIUM_ENGINE=$(ENGINE) VIBIUM_CAPABILITY_SUMMARY_FILE=$(CAP_SUMMARY_DIR)/js-async-$(ENGINE).ndjson \
		$(TIMEOUT_CMD) node --test $(TEST_FLAGS) --test-concurrency=$(JS_PARALLEL) \
		$(JS_ASYNC_ENGINE_TESTS) \
		tests/js/async/chrome-video.test.js \
		tests/js/async/pipe-launch.test.js \
		tests/js/async/event-setup-ordering.test.js; \
	EXIT=$$?; \
	node scripts/report-capability-summary.mjs $(CAP_SUMMARY_DIR)/js-async-$(ENGINE).ndjson; \
	exit $$EXIT

test-js-sync: build-go
	@echo "--- JS Sync Tests (parallel x$(JS_PARALLEL)) ---"
	@mkdir -p $(CAP_SUMMARY_DIR) && rm -f $(CAP_SUMMARY_DIR)/js-sync-$(ENGINE).ndjson
	VIBIUM_ENGINE=$(ENGINE) VIBIUM_CAPABILITY_SUMMARY_FILE=$(CAP_SUMMARY_DIR)/js-sync-$(ENGINE).ndjson \
		$(TIMEOUT_CMD) node --test $(TEST_FLAGS) --test-concurrency=$(JS_PARALLEL) \
		$(JS_SYNC_ENGINE_TESTS) \
		tests/js/sync/event-setup-ordering-sync.test.js; \
	EXIT=$$?; \
	node scripts/report-capability-summary.mjs $(CAP_SUMMARY_DIR)/js-sync-$(ENGINE).ndjson; \
	exit $$EXIT

test-js-process: build-go
	@echo "--- JS Process Tests (sequential) ---"
	$(TIMEOUT_CMD) node --test $(TEST_FLAGS) --test-concurrency=1 \
		tests/js/async/process.test.js \
		tests/js/sync/process.test.js

# Backward-compat aggregate: run all three JS test groups sequentially.
test-js: test-js-async test-js-sync test-js-process

test-js-engine: build-go
	@echo "--- JS Cross-Engine Tests ($(ENGINE), parallel x$(JS_PARALLEL)) ---"
	@mkdir -p $(CAP_SUMMARY_DIR) && rm -f $(CAP_SUMMARY_DIR)/js-engine-$(ENGINE).ndjson
	VIBIUM_ENGINE=$(ENGINE) VIBIUM_CAPABILITY_SUMMARY_FILE=$(CAP_SUMMARY_DIR)/js-engine-$(ENGINE).ndjson \
		$(TIMEOUT_CMD) node --test $(TEST_FLAGS) --test-concurrency=$(JS_PARALLEL) \
		$(JS_ASYNC_ENGINE_TESTS) $(JS_SYNC_ENGINE_TESTS); \
	EXIT=$$?; \
	node scripts/report-capability-summary.mjs $(CAP_SUMMARY_DIR)/js-engine-$(ENGINE).ndjson; \
	exit $$EXIT

# Run MCP server tests (sequential - browser sessions)
test-mcp: build-go
	@echo "--- MCP Server Tests ---"
	VIBIUM_ENGINE=$(ENGINE) $(TIMEOUT_CMD) node --test $(TEST_FLAGS) --test-concurrency=1 tests/mcp/server.test.js tests/mcp/page-pinning.test.js tests/mcp/page-isolation.test.js

# Run daemon tests (sequential - daemon lifecycle)
test-daemon: build-go
	@echo "--- Daemon Tests ---"
	VIBIUM_ENGINE=$(ENGINE) $(TIMEOUT_CMD) node --test $(TEST_FLAGS) --test-concurrency=1 tests/daemon/lifecycle.test.js tests/daemon/concurrency.test.js tests/daemon/cli-commands.test.js tests/daemon/find-refs.test.js tests/daemon/connect.test.js tests/daemon/recording.test.js tests/daemon/codegen.test.js tests/daemon/sessions.test.js tests/daemon/check.test.js tests/daemon/check-archive.test.js

# Run Python client tests
# PY_PARALLEL: pytest-xdist worker count. Each worker spawns its own Chrome,
# so each adds ~150 MB of memory pressure. Module-scoped browser fixture means
# xdist's default
# loadfile distribution gives each file to a single worker — safe under
# parallel since each file owns its own browser via conftest.py.
PY_PARALLEL ?= $(DEFAULT_PARALLEL)

# Ensure the Python client venv exists with the client + test deps installed.
PY_FLOOR := $(shell sed -n 's/^requires-python *= *">=\([0-9.]*\)".*/\1/p' clients/python/pyproject.toml)
PY_FLOOR_CHECK := import sys; sys.exit(sys.version_info < tuple(int(n) for n in '$(PY_FLOOR)'.split('.')))
# Sets py to $(PYTHON), else the newest python3.N on PATH, that meets PY_FLOOR.
PICK_PYTHON = py=; for p in $(PYTHON) $$(IFS=:; for d in $$PATH; do ls "$$d" 2>/dev/null; done | grep -E '^python3\.[0-9]+$$' | sort -u -t. -k2,2nr); do \
	if "$$p" -c "$(PY_FLOOR_CHECK)" 2>/dev/null; then py=$$p; break; fi; \
	done

python-venv:
	@cd clients/python && \
		$(PICK_PYTHON); \
		if [ -d .venv ] && ! ( . $(VENV_ACTIVATE) && python -c "$(PY_FLOOR_CHECK)" ) 2>/dev/null; then \
			echo "ERROR: clients/python/.venv uses $$( . $(VENV_ACTIVATE) && python --version 2>&1); the Python client needs $(PY_FLOOR)+." >&2; \
			echo "  Rebuild it (removes packages you added by hand):" >&2; \
			echo "    macOS/Linux:  $${py:-python3} -m venv --clear clients/python/.venv" >&2; \
			echo "    Windows:      py -3 -m venv --clear clients\\python\\.venv" >&2; \
			exit 1; \
		fi; \
		if [ ! -d .venv ]; then \
			if [ -z "$$py" ]; then \
				echo "ERROR: the Python client needs Python $(PY_FLOOR)+, but $(PYTHON) is $$($(PYTHON) --version 2>&1)." >&2; \
				echo "  macOS: brew install python" >&2; \
				echo "  Linux: install a newer python3 from your package manager" >&2; \
				echo "  Or name one: make test PYTHON=/path/to/python3" >&2; \
				exit 1; \
			fi; \
			"$$py" -m venv .venv; \
		fi && \
		. $(VENV_ACTIVATE) && \
		if ! python -c "import vibium, xdist" 2>/dev/null; then \
			python -m pip install --quiet --upgrade pip && \
			pip install -e ../../packages/python/$(PYTHON_PLATFORM_PKG) -e ".[test]"; \
		fi

# test_browser_modes.py is excluded here and run headed + serial by
# test-browser-modes (see the `test` target comment). test_firefox.py is
# excluded like the test-firefox target: it needs Firefox, which the
# chrome CI job does not install.
test-python: build-go install-engine python-venv
	@echo "--- Python Client Tests ($(ENGINE), parallel x$(PY_PARALLEL)) ---"
	@cd clients/python && \
		. $(VENV_ACTIVATE) && \
		VIBIUM_ENGINE=$(ENGINE) VIBIUM_BIN_PATH=$(CURDIR)/clicker/bin/vibium$(EXE) \
		$(TIMEOUT_CMD_ABS) python -m pytest ../../tests/py/ -v --tb=short -x -n $(PY_PARALLEL) --dist=loadfile \
			--ignore=../../tests/py/test_browser_modes.py \
			--ignore=../../tests/py/test_firefox.py

test-python-engine: build-go install-engine python-venv
	@echo "--- Python Cross-Engine Tests ($(ENGINE), parallel x$(PY_PARALLEL)) ---"
	@cd clients/python && \
		. $(VENV_ACTIVATE) && \
		VIBIUM_ENGINE=$(ENGINE) VIBIUM_BIN_PATH=$(CURDIR)/clicker/bin/vibium$(EXE) \
		$(TIMEOUT_CMD_ABS) python -m pytest ../../tests/py/engine/ -v --tb=short -x -n $(PY_PARALLEL) --dist=loadfile

# Focused Firefox installer/channel/video tests, JS and Python.
#
# Part of `make test`. The browser-launching cases self-skip when Firefox is
# absent, but the CLI channel/engine validation cases need no browser at all
# and run everywhere -- excluding the whole target once let a renamed CLI
# error reach CI green-locally, red-on-push. Where Firefox is missing this
# costs a few seconds of skips.
#
# The firefox CI job still runs this target directly with
# VIBIUM_REQUIRE_FIREFOX set, which turns those skips into failures. Run
# `make install-firefox` to exercise the full set locally.
test-firefox: build-go python-venv
	@echo "--- Firefox Tests ---"
	VIBIUM_BIN_PATH=$(CURDIR)/clicker/bin/vibium$(EXE) \
		$(TIMEOUT_CMD) node --test --test-timeout=$(FIREFOX_TEST_TIMEOUT) --test-force-exit --test-concurrency=1 tests/js/async/firefox.test.js
	@cd clients/python && \
		. $(VENV_ACTIVATE) && \
		VIBIUM_BIN_PATH=$(CURDIR)/clicker/bin/vibium$(EXE) \
		$(TIMEOUT_CMD_ABS) python -m pytest ../../tests/py/test_firefox.py -v --tb=short

# Headed browser-mode tests, one visible Chrome window at a time.
test-browser-modes: build-go install-browser python-venv
	@echo "--- Browser Mode Tests (headed, serial) ---"
	$(TIMEOUT_CMD) node --test $(TEST_FLAGS) --test-concurrency=1 tests/js/async/browser-modes.test.js
	@cd clients/python && \
		. $(VENV_ACTIVATE) && \
		VIBIUM_BIN_PATH=$(CURDIR)/clicker/bin/vibium$(EXE) \
		$(TIMEOUT_CMD_ABS) python -m pytest ../../tests/py/test_browser_modes.py -v --tb=short -x

# Build Java client JAR (dev — no native binaries, fast)
build-java: build-go
	@if [ ! -f clients/java/gradlew ]; then cd clients/java && gradle wrapper; fi
	cd clients/java && ./gradlew build -x test

# Run Java client tests
# JAVA_PARALLEL: number of parallel test JVMs (each spawns its own Chrome).
# Default 4; bump for faster CI on machines with more memory.
JAVA_PARALLEL ?= 3
test-java: build-go install-engine
	@echo "--- Java Client Tests ($(ENGINE), parallel x$(JAVA_PARALLEL)) ---"
	cd clients/java && VIBIUM_ENGINE=$(ENGINE) VIBIUM_BIN_PATH=$(CURDIR)/clicker/bin/vibium$(EXE) $(TIMEOUT_CMD_ABS) ./gradlew test -PjavaParallel=$(JAVA_PARALLEL)

test-java-engine: build-go install-engine
	@echo "--- Java Cross-Engine Tests ($(ENGINE), parallel x$(JAVA_PARALLEL)) ---"
	cd clients/java && VIBIUM_ENGINE=$(ENGINE) VIBIUM_BIN_PATH=$(CURDIR)/clicker/bin/vibium$(EXE) $(TIMEOUT_CMD_ABS) ./gradlew test -PcapabilityOnly -PjavaParallel=$(JAVA_PARALLEL)

test-engine: test-cli-shared test-js-engine test-python-engine test-java-engine

test-firefox-capabilities: build-go install-firefox
	@"$(MAKE)" test-engine ENGINE=firefox

# Browser-free cross-surface API drift check. docs/reference/api.md is the
# spec: fails on a malformed doc or on a client column claiming a symbol the
# client does not export. Undocumented extras are reported but do not fail.
check-api-drift: python-venv build-js build-go
	@echo "--- API Drift Check (spec + all surfaces) ---"
	cd clicker && go run ./cmd/apidrift validate -spec ../docs/reference/api.md
	@cd clients/python && . $(VENV_ACTIVATE) && python ../../scripts/apidrift_python.py | \
		(cd ../../clicker && go run ./cmd/apidrift check -surface python -spec ../docs/reference/api.md -actual -)
	@node scripts/apidrift_js.js | \
		(cd clicker && go run ./cmd/apidrift check -surface js -spec ../docs/reference/api.md -actual -)
	@cd clients/java && ./gradlew -q compileJava && cd ../.. && $(PYTHON) scripts/apidrift_java.py | \
		(cd clicker && go run ./cmd/apidrift check -surface java -spec ../docs/reference/api.md -actual -)
	@./clicker/bin/vibium$(EXE) commands | \
		(cd clicker && go run ./cmd/apidrift check -surface cli -spec ../docs/reference/api.md -actual -)
	@cd clicker && go run ./cmd/apidrift mcp-surface | go run ./cmd/apidrift check -surface mcp -spec ../docs/reference/api.md -actual -

test-capability-audit: build-js python-venv
	@echo "--- Browser-free Chrome Capability Audit ---"
	node scripts/audit-node-capability-imports.mjs
	node scripts/test-node-capability-fixture.mjs
	@mkdir -p $(CAP_SUMMARY_DIR) && rm -f $(CAP_SUMMARY_DIR)/audit.ndjson
	VIBIUM_ENGINE=chrome VIBIUM_CAPABILITY_AUDIT=1 VIBIUM_CAPABILITY_COLLECT_ONLY=1 \
		VIBIUM_CAPABILITY_SUMMARY_FILE=$(CAP_SUMMARY_DIR)/audit.ndjson \
		node --test --test-reporter=dot --test-concurrency=1 $(CLI_ENGINE_TESTS) \
		$(JS_ASYNC_ENGINE_TESTS) $(JS_SYNC_ENGINE_TESTS); \
	EXIT=$$?; \
	node scripts/report-capability-summary.mjs $(CAP_SUMMARY_DIR)/audit.ndjson; \
	exit $$EXIT
	@cd clients/python && . $(VENV_ACTIVATE) && \
		VIBIUM_ENGINE=chrome python -m pytest ../../tests/py/engine/ --collect-only -q --capability-audit
	@cd clients/python && . $(VENV_ACTIVATE) && \
		VIBIUM_ENGINE=chrome python ../../scripts/test_pytest_capability_fixture.py
	cd clients/java && VIBIUM_ENGINE=chrome VIBIUM_CAPABILITY_AUDIT=1 ./gradlew validateCapabilityMarkers compileTestJava
	./scripts/test-java-capability-fixture.sh

# Package Java JAR with native binaries
# Build the uploadable Maven Central bundle: cross-compiled binaries, a signed
# and verified staging tree, and vibium-bundle.zip at the repo root.
#
# Packaging only: run the tests with make test-java, which supplies
# VIBIUM_BIN_PATH so a globally installed vibium cannot outrank the build
# under test (#331), and the dead-GPU shim.
#
# See docs/contributing/publish-java-maven-central.md for the upload steps.
package-java: build-go-all
	cd clients/java && ./gradlew clean publish
	@"$(MAKE)" --no-print-directory verify-staged-java
	@rm -f $(CURDIR)/vibium-bundle.zip
	@cd clients/java/build/staging-deploy && zip -qr $(CURDIR)/vibium-bundle.zip \
		com/ -x 'com/vibium/vibium/maven-metadata.xml*'
	@echo "package-java: vibium-bundle.zip ready to upload"

# Assert the staged tree is uploadable before it is zipped. Gradle's
# verifyNativeBinaries covers the JAR contents; signing has no such guard, and
# an unsigned stage is only rejected later by Central. Maven Central releases
# are immutable, so every check here is cheaper than the alternative.
verify-staged-java:
	@version=$$(cat VERSION); \
	dir="clients/java/build/staging-deploy/com/vibium/vibium/$$version"; \
	if [ ! -d "$$dir" ]; then echo "package-java: $$dir missing" >&2; exit 1; fi; \
	fail=0; \
	for artifact in "vibium-$$version.jar" "vibium-$$version-sources.jar" \
			"vibium-$$version-javadoc.jar" "vibium-$$version.pom"; do \
		if [ ! -f "$$dir/$$artifact" ]; then echo "package-java: missing $$artifact" >&2; fail=1; \
		elif [ ! -f "$$dir/$$artifact.asc" ]; then echo "package-java: $$artifact is not signed" >&2; fail=1; fi; \
	done; \
	natives=$$(jar tf "$$dir/vibium-$$version.jar" 2>/dev/null | grep -c 'natives/vibium' || true); \
	if [ "$$natives" -ne 5 ]; then echo "package-java: JAR carries $$natives of 5 native binaries" >&2; fail=1; fi; \
	if [ "$$fail" -ne 0 ]; then exit 1; fi; \
	echo "package-java: $$version staged, 4 artifacts signed, $$natives natives"

# Interactive JShell with the Java client
jshell: build-java
	VIBIUM_BIN_PATH=$(CURDIR)/clicker/bin/vibium$(EXE) jshell --class-path "$$(find clients/java/build/libs -name 'vibium-*.jar' ! -name '*-sources*' ! -name '*-javadoc*' | head -1):$$(find clients/java/build/dependencies -name '*.jar' | paste -sd ':' -)"

# Clean Java build artifacts
clean-java:
	cd clients/java && ./gradlew clean

# Kill zombie Chrome and chromedriver processes
double-tap:
	@echo "Killing zombie processes..."
ifeq ($(OS),Windows_NT)
	@cmd //c "taskkill /F /IM chrome.exe" 2>/dev/null || true
	@cmd //c "taskkill /F /IM chromedriver.exe" 2>/dev/null || true
else
	@pkill -9 -f 'Chrome for [T]esting' 2>/dev/null || true
	@pkill -9 -f 'chrome-for-testin[g]' 2>/dev/null || true
	@pkill -9 -f 'chromedrive[r]' 2>/dev/null || true
	@pkill -9 -f 'sync-test-server.j[s]' 2>/dev/null || true
endif
	@sleep 1
	@echo "Done."

# Clean Go binaries
clean-go:
	rm -rf clicker/bin

# Clean JS dist
clean-js:
	rm -rf clients/javascript/dist

# Clean built npm packages
clean-npm-packages:
	rm -f packages/*/bin/vibium packages/*/bin/vibium.exe
	rm -rf packages/vibium/dist
	rm -f packages/*/*.tgz
	rm -f packages/*/LICENSE packages/*/NOTICE clients/javascript/LICENSE clients/javascript/NOTICE

# Clean Python packages (venv, dist, platform binaries)
clean-python-packages:
	rm -rf clients/python/.venv clients/python/dist
	rm -f packages/python/*/src/*/bin/vibium packages/python/*/src/*/bin/vibium.exe
	rm -rf packages/python/*/dist
	rm -f packages/python/*/LICENSE packages/python/*/NOTICE clients/python/LICENSE clients/python/NOTICE

# Clean all built packages (npm + Python)
clean-packages: clean-npm-packages clean-python-packages

# Clean cached Chrome for Testing
clean-cache:
ifeq ($(OS),Windows_NT)
	rm -rf "$$LOCALAPPDATA/vibium/chrome-for-testing"
else
	rm -rf ~/Library/Caches/vibium/chrome-for-testing
	rm -rf ~/.cache/vibium/chrome-for-testing
endif

# Clean everything (binaries + JS dist + packages + cache)
clean-all: clean-go clean-js clean-packages clean-cache

# Alias for clean-go + clean-js
clean: clean-go clean-js

# Show current version
get-version:
	@cat VERSION

# Update version across all packages
# Usage: make set-version VERSION=x.x.x  (or V=x.x.x)
set-version:
	@if [ -z "$(VERSION)" ]; then echo "Usage: make set-version VERSION=x.x.x"; exit 1; fi
	@node scripts/set-version.mjs --version "$(VERSION)"
	@# Regenerate package-lock.json with new versions
	@rm -f package-lock.json
	@npm install --package-lock-only --silent
	@# The just-bumped @vibium/* platform packages aren't published to npm yet, so
	@# npm leaves their lockfile entries without a version field. That crashes
	@# `npm install` on fresh clones with "Invalid Version: " during dedupe. Backfill
	@# the version so the lockfile is valid; npm fills in resolved/integrity on the
	@# first real install once the packages are published.
	@VIBIUM_VERSION="$(VERSION)" node -e 'const fs=require("fs"),f="package-lock.json",v=process.env.VIBIUM_VERSION,l=JSON.parse(fs.readFileSync(f,"utf8"));let n=0;for(const[k,e]of Object.entries(l.packages||{}))if(/(^|\/)@vibium\//.test(k)&&e&&e.version==null){e.version=v;n++}fs.writeFileSync(f,JSON.stringify(l,null,2)+"\n");console.log("Backfilled "+n+" @vibium lockfile entr"+(n===1?"y":"ies")+" with version "+v)'
	@echo "Updated version to $(VERSION) in all files"
	@echo "Files updated:"
	@echo "  - VERSION"
	@echo "  - package.json (root)"
	@echo "  - packages/vibium/package.json (including optionalDependencies)"
	@echo "  - packages/*/package.json (5 platform packages)"
	@echo "  - clients/javascript/package.json"
	@echo "  - clients/python/pyproject.toml (version + dependencies)"
	@echo "  - clients/python/src/vibium/__init__.py"
	@echo "  - packages/python/*/pyproject.toml (5 platform packages)"
	@echo "  - packages/python/*/src/*/__init__.py (5 platform packages)"
	@echo "  - package-lock.json (regenerated)"
	@echo "  - README.md, CONTRIBUTING.md, docs/tutorials/getting-started-java.md,"
	@echo "    docs/tutorials/remote-browser.md (Maven coordinates)"
	@echo "  - clicker/cmd/clicker/diagnostics.go (sample output of vibium version)"

# Show available targets
help:
	@echo "Available targets:"
	@echo ""
	@echo "Build:"
	@echo "  make                       - Build everything (default)"
	@echo "  make build-go              - Build vibium binary"
	@echo "  make build-js              - Build JS client"
	@echo "  make build-java            - Build Java client JAR"
	@echo "  make jshell                - Interactive JShell with the Java client"
	@echo "  make build-go-all          - Cross-compile vibium for all platforms"
	@echo ""
	@echo "Package:"
	@echo "  make package               - Build all packages (npm + Python)"
	@echo "  make package-js            - Build npm packages only"
	@echo "  make package-python        - Build Python wheels only"
	@echo "  make package-java          - Build the signed Maven Central bundle"
	@echo ""
	@echo "Test:"
	@echo "  make test                  - Build everything and run all tests (CLI + JS + MCP + Python + Java)"
	@echo "  make test-cli              - Run CLI tests only"
	@echo "  make test-js               - Run JS library tests only"
	@echo "  make test-mcp              - Run MCP server tests only"
	@echo "  make test-daemon           - Run daemon lifecycle tests"
	@echo "  make test-python           - Run Python client tests"
	@echo "  make test-browser-modes    - Run headed browser-mode tests (JS + Python, serial)"
	@echo "  make test-java             - Run Java client tests"
	@echo "  make test-firefox          - Run Firefox installer/channel/video tests"
	@echo "                               (browser cases skip without Firefox)"
	@echo "  make test SUITE_PARALLEL=n - Suites to run at once (default 1; the"
	@echo "                               per-suite fan-out multiplies it)"
	@echo "  make test VM_FAST_LAUNCH=1 - macOS VM only: force the dead-GPU shim on"
	@echo "                               (0 to force off). Auto-detected otherwise."
	@echo ""
	@echo "Other:"
	@echo "  make install-browser       - Install Chrome for Testing"
	@echo "  make install-firefox       - Install Firefox (channel via VIBIUM_ENGINE_CHANNEL)"
	@echo "  make deps                  - Install npm dependencies"
	@echo "  make serve                 - Start proxy server on :9515"
	@echo "  make double-tap            - Kill zombie Chrome/chromedriver processes"
	@echo "  make get-version           - Show current version"
	@echo "  make set-version VERSION=x.x.x - Set version across all packages (V= also works)"
	@echo ""
	@echo "Clean:"
	@echo "  make clean                 - Clean binaries and JS dist"
	@echo "  make clean-go              - Clean Go binaries"
	@echo "  make clean-js              - Clean JS client dist"
	@echo "  make clean-npm-packages    - Clean built npm packages"
	@echo "  make clean-python-packages - Clean Python packages"
	@echo "  make clean-packages        - Clean all packages (npm + Python)"
	@echo "  make clean-java            - Clean Java build artifacts"
	@echo "  make clean-cache           - Clean cached Chrome for Testing"
	@echo "  make clean-all             - Clean everything"
	@echo ""
	@echo "  make help                  - Show this help"

# Check acceptance across the existing pipe and MCP surfaces.
test-check: build-go build-js build-java python-venv
	@echo "--- Check Tests ($(ENGINE)) ---"
	VIBIUM_ENGINE=$(ENGINE) node --test --test-concurrency=1 tests/check/surfaces.test.js tests/daemon/check.test.js tests/daemon/check-lifecycle.test.js tests/daemon/check-archive.test.js

# Deterministic native-provider contracts, live browser behavior, and SDK parity.
# Real-provider runs are opt-in; no credentials or local model server required.
test-run: build-go build-js build-java python-venv
	@echo "--- Run Tests ($(ENGINE)) ---"
	VIBIUM_ENGINE=$(ENGINE) node --test --test-concurrency=1 tests/naming/*.test.js tests/run/cli.test.js tests/run/overrides.test.js tests/run/surfaces.test.js tests/run/live.test.js

# Say and listen through each client library: on WAV files with no browser,
# and through a page. No speech engine, key or sound card is needed.
test-speech: build-go build-js build-java python-venv
	@echo "--- Speech Client Tests ($(ENGINE)) ---"
	VIBIUM_ENGINE=$(ENGINE) node --test --test-concurrency=1 tests/speech/client-js.test.js tests/speech/surfaces.test.js
