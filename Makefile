# Makefile for RunOS CLI

# Color codes for output
GREEN := \033[0;32m
RED := \033[0;31m
BLUE := \033[0;34m
CYAN := \033[0;36m
GRAY := \033[0;90m
NC := \033[0m

# Extract version from latest git tag (falls back to "dev")
VERSION := $(shell git describe --tags --abbrev=0 2>/dev/null | sed 's/^v//' || echo "dev")
LOCAL_BIN_DIR ?= $(HOME)/.local/bin

# Default target
.DEFAULT_GOAL := help

# ============================================================================
# Development
# ============================================================================

.PHONY: local
local: clean
	$(eval BUILD_STAMP := dev-$(shell date -u +%Y-%m-%dT%H:%M:%SZ))
	@go build -ldflags="-X github.com/runos-official/cli/version.Version=$(BUILD_STAMP)" -o runos .
	@mkdir -p "$(LOCAL_BIN_DIR)"
	@rm -f "$(LOCAL_BIN_DIR)/runos"
	@cp runos "$(LOCAL_BIN_DIR)/"
	@xattr -c "$(LOCAL_BIN_DIR)/runos" 2>/dev/null || true
	@echo "$(GREEN)Installed runos $(BUILD_STAMP) to $(LOCAL_BIN_DIR)/runos$(NC)"

.PHONY: build
build:
	@go build -ldflags="-X github.com/runos-official/cli/version.Version=$(VERSION)" -o runos .

.PHONY: test
test:
	@echo "$(GRAY)[`date '+%H:%M:%S'`]$(NC) $(BLUE)Running tests...$(NC)"
	@scripts/go_test.sh ./...
	@echo "$(GRAY)[`date '+%H:%M:%S'`]$(NC) $(GREEN)Tests passed$(NC)"

.PHONY: clean
clean:
	@rm -f runos

# ============================================================================
# Leak gate (PUBLIC repo)
# ============================================================================

# Install the tracked git hooks for this clone. .git/hooks is not tracked, so
# every clone must do this once. Run it right after you clone.
.PHONY: hooks
hooks:
	@git config core.hooksPath .githooks
	@echo "$(GREEN)core.hooksPath = .githooks$(NC) (pre-commit now runs leakcheck on the staged diff)"

# Scan every tracked file for credentials and un-baselined internal identifiers.
.PHONY: leakcheck
leakcheck:
	@python3 scripts/leakcheck.py

# Scan only the staged diff, the same way the pre-commit hook does.
.PHONY: leakcheck-staged
leakcheck-staged:
	@python3 scripts/leakcheck.py --staged

# Ratchet the baseline down after you REMOVE an identifier from the source.
# Never run this to get a new identifier past the gate.
.PHONY: leakcheck-update
leakcheck-update:
	@python3 scripts/leakcheck.py --update

# Test the checker itself: what it must catch and what it must not.
.PHONY: leakcheck-test
leakcheck-test:
	@python3 scripts/leakcheck_test.py

# The contract with RunOS Desktop (docs/desktop-contract.md): every JSON output Desktop decodes, the
# error text it shows, and the version it compares. Only these tests run, so it takes seconds.
.PHONY: desktopcontract
desktopcontract:
	@scripts/go_test.sh ./internal/desktopcontract/ ./internal/vpn/ ./cmd/ -run '^TestDesktopContract'

# Replay the release record-ref rule in a scratch bare repo: two consecutive
# releases, a stale local copy, both refusals, the objective-scoped exemption,
# the explicit lease and an unreachable origin, then the prod record: main as a
# record argument refused, a final fast-forwarding main, a diverged or missing
# main refused. Needs no network, no gh, no go.
.PHONY: replay-record-ref
replay-record-ref:
	@bash scripts/record_ref_replay.sh

# Replay the main-line hotfix recipe in scratch repos: the dry run, every refusal (main ancestry,
# next patch, tag, changelog, tree, branch name), the sensitivity scan, the fast-forward of main and
# the shape of .foreman/pipelines/hotfix-main.yml. Needs no network, no gh and no go.
.PHONY: replay-hotfix
replay-hotfix:
	@bash scripts/hotfix_replay.sh

# Fail on a tracked file leakcheck cannot READ. leakcheck reads UTF-8 text; a
# file holding a NUL byte or other bytes is read best effort at most, and some
# encodings escape it entirely (measured on checker 1.2.0: a token in a UTF-32
# file, and a token broken up by NUL bytes, both pass with exit 0). This target
# turns such a file into a decision somebody records, not a silent gap.
.PHONY: unscannable
unscannable:
	@python3 scripts/unscannable_check.py

# ============================================================================
# macOS DNS publish probe (opt-in, needs sudo)
# ============================================================================

# Times how long macOS takes to list a scratch zone published four ways, interleaved, and prints a
# latency table: A the old truncate+write resolver file, B the atomic resolver file, C the atomic file
# plus a network-change nudge (notifyutil) as root, D the dynamic-store entry the daemon publishes first.
# It builds as you and runs only the test binary under sudo. It writes scratch zones under example.test
# to /etc/resolver and the system dynamic store, removes them on exit and on Ctrl-C, and refuses to touch
# anything without the RunOS marker or the probe's own service id. Turn the VPN off first (runos vpn
# down): it refuses to start while the VPN's own DNS state is on the Mac.
# N is the runs per method (default 5). EXTRA=1 adds method E, the store's DNS entry without the IPv4 entry.
# Usage: make dnsprobe   or   make dnsprobe N=10 EXTRA=1
.PHONY: dnsprobe
dnsprobe:
	@test "$$(uname)" = Darwin || { echo "$(RED)the DNS publish probe is for macOS$(NC)"; exit 1; }
	@dir=$$(mktemp -d) && trap 'rm -rf "$$dir"' EXIT && \
	  go test -c -tags probe -o "$$dir/dnsprobe.test" ./internal/vpn && \
	  echo "$(CYAN)Running the probe under sudo (scratch zones in /etc/resolver and the dynamic store, removed afterwards)$(NC)" && \
	  sudo env RUNOS_DNS_PROBE=1 RUNOS_DNS_PROBE_VIA=make RUNOS_DNS_PROBE_N=$(or $(N),5) RUNOS_DNS_PROBE_EXTRA=$(or $(EXTRA),0) \
	    "$$dir/dnsprobe.test" -test.run '^TestDNSPublishProbe$$' -test.v -test.timeout 90m

# ============================================================================
# Release
# ============================================================================

# Cut a release: runs every gate (build/vet/test/make local), fast-forwards
# main to dev, tags, pushes, watches CI, and verifies the attestation.
# Usage: make release VERSION=v1.7.0   (add CHECK=1 to run gates only, no push)
.PHONY: release
release:
	@printf '%s\n' '$(VERSION)' | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$$' || \
		{ echo "$(RED)set VERSION to a version, e.g. make release VERSION=v1.7.0$(NC)"; exit 1; }
	@scripts/release.sh $(VERSION) $(if $(CHECK),--check,)

.PHONY: version
version:
	@echo "$(VERSION)"

# ============================================================================
# Help
# ============================================================================

.PHONY: help
help:
	@echo "$(CYAN)RunOS CLI$(NC)"
	@echo ""
	@echo "  make local    Build and install to ~/.local/bin"
	@echo "  make build    Build binary for current platform"
	@echo "  make test     Run tests"
	@echo "  make version  Show current version"
	@echo "  make clean    Remove build artifacts"
	@echo ""
	@echo "  make hooks            Install the tracked git hooks (run once per clone)"
	@echo "  make leakcheck        Scan every tracked file for leaks (PUBLIC repo gate)"
	@echo "  make leakcheck-staged Scan only the staged diff"
	@echo "  make leakcheck-update Ratchet the baseline down after removing an identifier"
	@echo "  make leakcheck-test   Test the leak checker itself"
	@echo "  make dnsprobe         Time macOS DNS pick-up of four publish methods, file and dynamic store (sudo, opt-in)"
	@echo "  make replay-record-ref Replay the release record-ref rule in a scratch repo"
	@echo "  make unscannable      Fail on a tracked file leakcheck cannot read"
	@echo ""
	@echo "  make release VERSION=vX.Y.Z         Cut a release (gates, tag, push, verify)"
	@echo "  make release VERSION=vX.Y.Z CHECK=1 Run release gates only, no tag/push"
	@echo ""
	@echo "Release runs scripts/release.sh: build/vet/test/make local, fast-forward"
	@echo "main to dev, tag, push, watch CI, and verify the build-provenance attestation."
