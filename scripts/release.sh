#!/usr/bin/env bash
#
# RunOS CLI release runbook: deterministic, fail-fast, automation-friendly.
#
# Usage:
#   scripts/release.sh v1.7.0          # full release
#   scripts/release.sh v1.7.0 --check  # run every gate, stop before tag/push
#   scripts/release.sh "" --check      # code gates only (step 2) on the checked-out
#                                      # commit: no version, so no preflight
#   make release VERSION=v1.7.0        # same, via the Makefile
#
# What it does, in order (any failure aborts before the tag is created):
#   1. Preflight   - tools present, VERSION well-formed, tag not already taken,
#                    CHANGELOG has a matching section, working tree clean & synced,
#                    sensitivity scan (PUBLIC repo: fail closed on secret-shaped
#                    content in the deploy payload).
#   2. Code gates  - leak gate (PUBLIC repo: whole-tree scan for credentials and
#                    un-baselined internal identifiers, cannot be skipped), then
#                    go build ./..., go vet ./..., go test ./..., make local.
#   3. Deploy      - tag the dev commit and push the tag + dev. The record
#                    branches are not touched until step 6.
#   4. CI watch    - wait for the Release workflow run for this tag to succeed.
#   5. Attest      - download a published asset and verify its build-provenance
#                    attestation is bound to release.yml @ refs/tags/<VERSION>.
#   6. Record      - only after a successful deploy, through scripts/record_ref.sh,
#                    which the pipeline calls too. A candidate advances the
#                    `deployed` branch to the shipped commit. A FINAL advances
#                    `deployed` and then fast-forwards `main`, the prod record,
#                    to the commit its tag names. Fast-forward only: a diverged
#                    main is refused and nothing is forced.
#
# Branch model: dev = local development; deployed = the last commit that was
# tagged, candidate or final (advanced by this script on success); main = the prod
# record, moved only by a final, to the final's commit. A final also needs main to
# be an ancestor of dev, which the preflight checks before any tag exists.
#
# This is the single source of truth for deploying the CLI. foreman (or any agent
# driven by the poller) should invoke this (or `make release`) rather than running
# git/gh by hand. The CLI ships as GitHub release artifacts, so "deploy" == this
# release. The installer accepts a version only when its digests are in the release
# registry. This script does not write there: a Foreman pipeline registers what it
# releases, and a release by hand needs the command that the last line prints.
#
set -euo pipefail

# ---- constants -------------------------------------------------------------
INTEGRATION_BRANCH="${RUNOS_RELEASE_INTEGRATION_BRANCH-dev}"
# The branch recording what has shipped. Overridable so an OBJECTIVE-SCOPED
# release can record to its own ref instead of the shared one (item 198): a
# mid-objective RC that advances `deployed` to an unmerged item branch leaves
# it no longer an ancestor of dev, and the preflight below then refuses every
# later release until someone force-pushes it back. That happened twice.
# The gate and the advance MUST read the same value, or the gate validates one
# ref while the pipeline moves another. Default is unchanged, so a plain
# `scripts/release.sh` from dev behaves exactly as before.
# Both now go through scripts/record_ref.sh, so they read the same value by
# construction rather than by two copies agreeing.
RECORD_REQUEST="${RUNOS_RELEASE_RECORD_BRANCH:-}"
# The prod record. A prod target holds deployed_branch: main, so the pipeline hands
# it over here. It is NOT a candidate record: it is resolved below, once the version
# says whether this is a final.
PROD_BRANCH="main"
RELEASE_WORKFLOW="release.yml"
ATTEST_ASSET="runos-linux-amd64.tar.gz"  # representative asset for attestation check
CI_POLL_SECONDS=10
CI_MAX_WAIT_SECONDS=900

# ---- output helpers --------------------------------------------------------
GREEN='\033[0;32m'; BLUE='\033[0;34m'; RED='\033[0;31m'; YELLOW='\033[0;33m'; GRAY='\033[0;90m'; NC='\033[0m'
step() { printf "${BLUE}==>${NC} %s\n" "$1"; }
ok()   { printf "${GREEN} ok${NC} %s\n" "$1"; }
warn() { printf "${YELLOW}  !${NC} %s\n" "$1"; }
die()  { printf "${RED}FAIL${NC} %s\n" "$1" >&2; exit 1; }

# ---- code gates (step 2) ---------------------------------------------------
# One definition site for the code gates, in release order. A release runs them on
# the branch it tags; the no-version check runs them on the checked-out commit.
run_code_gates() {
  # ---- Leak gate: internal identifiers (PUBLIC repo) -----------------------
  # The sensitivity scan covers CREDENTIAL shapes in the payload diff. This gate
  # covers the other half of the rule, INTERNAL IDENTIFIERS (lab machine names,
  # account ids, IP address literals), and it reads the WHOLE TRACKED TREE, not
  # the diff, because a public repo publishes the tree and not just the newest
  # commits.
  #
  # It is a ratchet, not a blanket ban: findings already recorded in
  # scripts/leakcheck.baseline pass, anything NEW fails. That is deliberate. A
  # blanket ban on a repo that already carries published violations would block
  # every commit and get the gate switched off within a day.
  #
  # This gate CANNOT be skipped. The pre-commit hook in .githooks/ runs the same
  # checker over the staged diff and CAN be skipped with --no-verify, which is why
  # this one exists.
  step "Leak gate (public repo, whole tree)"
  command -v python3 >/dev/null 2>&1 || die "python3 is required for the leak gate"
  local leak_output scan_output
  if ! leak_output="$(python3 "$REPO_ROOT/scripts/leakcheck.py" 2>&1)"; then
    printf '%s\n' "$leak_output" >&2
    die "leak gate failed (public repo): remove the identifiers above before releasing. Do not hand-edit scripts/leakcheck.baseline."
  fi
  ok "$(printf '%s' "$leak_output" | tail -1)"

  # ---- Scannability gate: leakcheck must be able to READ every tracked file -
  # The gate above only fully reads UTF-8 text. Up to checker 1.1.0 it SKIPPED
  # anything else in silence. From 1.2.0 it recovers printable runs from the raw
  # bytes, which is best effort and not a scan: measured on 1.2.0, a token in a
  # UTF-32 file and a token broken up by NUL bytes both passed it with exit 0.
  #
  # So a tracked file leakcheck cannot read is a hole in the gate above, and this
  # turns it into a hard failure. A file that has to stay unreadable is declared
  # in ALLOWED in scripts/unscannable_check.py, with a reason, by somebody who
  # has read it. This gate CANNOT be skipped either.
  step "Scannability gate (leakcheck must be able to read every tracked file)"
  if ! scan_output="$(python3 "$REPO_ROOT/scripts/unscannable_check.py" 2>&1)"; then
    printf '%s\n' "$scan_output" >&2
    die "scannability gate failed (public repo): leakcheck cannot read the files above, so it did not really scan them."
  fi
  ok "$(printf '%s' "$scan_output" | tail -1)"

  step "Build"
  go build ./... || die "go build failed"
  ok "go build"

  step "Vet"
  go vet ./... || die "go vet failed"
  ok "go vet"

  step "Test"
  "$REPO_ROOT/scripts/go_test.sh" ./... || die "go test failed"
  ok "go test"

  step "make local (build and install)"
  if [[ "$CHECK_ONLY" == "true" ]]; then
    check_bin_dir="$(mktemp -d "${TMPDIR:-/tmp}/runos-release-check.XXXXXX")"
    trap 'rm -rf -- "$check_bin_dir"' EXIT
    make local LOCAL_BIN_DIR="$check_bin_dir" || die "make local failed"
  else
    make local || die "make local failed"
  fi
  ok "make local"
}

# ---- args ------------------------------------------------------------------
# At most one version and one --check, in either order. Any other argument is a
# usage error: a dropped or ignored argument changes which run happens (a version
# after --check became a code-gates-only run; a misspelt --check became a release).
USAGE="usage: scripts/release.sh vX.Y.Z [--check]"
VERSION=""
VERSION_SEEN="false"
CHECK_ONLY="false"
for arg in "$@"; do
  if [[ "$arg" == "--check" && "$CHECK_ONLY" == "false" ]]; then
    CHECK_ONLY="true"
  elif [[ "$VERSION_SEEN" == "false" ]]; then
    VERSION="$arg"
    VERSION_SEEN="true"
  else
    die "$USAGE (unexpected argument '$arg')"
  fi
done

# No version is valid only with --check: the objective baseline runs the Gate chain
# step that way, on a detached commit with no release behind it. It gets the code
# gates alone. Without --check, no version stays a usage error.
[[ -n "$VERSION" || "$CHECK_ONLY" == "true" ]] || die "$USAGE"
[[ -z "$VERSION" || "$VERSION" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ ]] || \
  die "VERSION must look like v1.7.0 (got '$VERSION')"

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_ROOT"

# The no-version check returns here, before every branch and record check, so it
# ignores both branch variables. It never checks out, fetches, calls gh, tags or
# pushes: it exits before step 3, as every --check does.
if [[ -z "$VERSION" ]]; then
  warn "no version: running the code gates only on $(git rev-parse --short HEAD). The release preflight and the payload sensitivity scan need a version and a release target, so they do not run. This is not a release check."
  run_code_gates
  printf "${GREEN}All code gates passed.${NC} No version: the release preflight and the payload sensitivity scan did not run, and nothing was tagged or pushed. This is not a release check.\n"
  exit 0
fi

# Foreman tags the objective branch after --check. Test that same source and
# keep its record separate from the shared release branches.
if [[ "$INTEGRATION_BRANCH" != dev ]]; then
  [[ "$CHECK_ONLY" == true && "$VERSION" =~ ^v[0-9]+\.[0-9]+\.[0-9]+-rc\.[0-9]+$ ]] || \
    die "an objective branch requires a release candidate in --check mode"
  [[ "$INTEGRATION_BRANCH" =~ ^fm/obj-([1-9][0-9]*)-[a-z0-9-]+$ ]] || \
    die "invalid objective integration branch"
  [[ "$RECORD_REQUEST" == "deployed-rc/obj-${BASH_REMATCH[1]}" ]] || \
    die "the record branch must match the objective integration branch"
  [[ "$(git symbolic-ref --quiet --short HEAD)" == "$INTEGRATION_BRANCH" ]] || \
    die "check out the objective integration branch before running its release gates"
elif [[ "$RECORD_REQUEST" == deployed-rc/* ]]; then
  die "an objective record branch requires its matching objective integration branch"
fi
if [[ -n "$RECORD_REQUEST" ]]; then
  [[ "$RECORD_REQUEST" != -* && "$RECORD_REQUEST" != *'{'* && "$RECORD_REQUEST" != *'}'* ]] && \
    git check-ref-format "refs/heads/$RECORD_REQUEST" || die "invalid release record branch"
fi

# Which branches does this release record on?
#   - No record requested (a person at a terminal): a candidate records on
#     `deployed`; a final is the prod release, so it also moves main.
#   - main requested (the prod target): only a final may, and `deployed` stays the
#     record that the candidate checks read.
#   - Anything else (a dev target, or the ref Foreman scopes to one objective):
#     that branch is the record, and main is never touched.
if [[ -z "$RECORD_REQUEST" ]]; then
  DEPLOYED_BRANCH="deployed"
  if [[ "$VERSION" == *-* ]]; then RELEASE_ENV="dev"; else RELEASE_ENV="prod"; fi
elif [[ "$RECORD_REQUEST" == "$PROD_BRANCH" ]]; then
  [[ "$VERSION" != *-* ]] || die "$VERSION is a candidate and must not record on $PROD_BRANCH: only a final on a prod target moves it"
  DEPLOYED_BRANCH="deployed"
  RELEASE_ENV="prod"
else
  DEPLOYED_BRANCH="$RECORD_REQUEST"
  RELEASE_ENV="dev"
fi
if [[ "$RELEASE_ENV" == "prod" ]]; then RECORD_BRANCH="$PROD_BRANCH"; else RECORD_BRANCH="$DEPLOYED_BRANCH"; fi

# =============================================================================
# 1. Preflight
# =============================================================================
step "Preflight ($VERSION)"
for tool in git go gh; do
  command -v "$tool" >/dev/null 2>&1 || die "required tool not found: $tool"
done
gh auth status >/dev/null 2>&1 || die "gh is not authenticated (run: gh auth login)"

git rev-parse --git-dir >/dev/null 2>&1 || die "not inside a git repository"
NWO="$(gh api 'repos/{owner}/{repo}' --jq .full_name)"
ok "repo $NWO"

# Tag must not already exist (locally or on the remote).
git fetch --quiet --tags origin
if git rev-parse -q --verify "refs/tags/$VERSION" >/dev/null; then
  die "tag $VERSION already exists locally"
fi
if git ls-remote --exit-code --tags origin "refs/tags/$VERSION" >/dev/null 2>&1; then
  die "tag $VERSION already exists on origin"
fi

# CHANGELOG must carry a section for this version. An -rc.N (or any
# prerelease) tag maps to its BASE version's section: dev RCs and the final
# prod release of the same vX.Y.Z share one set of notes, so we strip the
# prerelease suffix before looking it up (v1.11.2-rc.1 -> v1.11.2).
CHANGELOG_VERSION="${VERSION%%-*}"
grep -qE "^## ${CHANGELOG_VERSION//./\\.}([[:space:]]|$)" CHANGELOG.md || \
  die "CHANGELOG.md has no '## $CHANGELOG_VERSION' section (add release notes first)"
ok "CHANGELOG has a $CHANGELOG_VERSION section"

# Working tree must be clean.
[[ -z "$(git status --porcelain)" ]] || die "working tree is dirty; commit or stash first"

# The source branch must exist and be in sync with origin. main is
# inspected only for a final on a prod target, below.
git fetch --quiet origin "$INTEGRATION_BRANCH"
git rev-parse -q --verify "refs/heads/$INTEGRATION_BRANCH" >/dev/null || die "missing local branch: $INTEGRATION_BRANCH"
[[ "$(git rev-parse "$INTEGRATION_BRANCH")" == "$(git rev-parse "origin/$INTEGRATION_BRANCH")" ]] || \
  die "$INTEGRATION_BRANCH is not in sync with origin/$INTEGRATION_BRANCH (push or pull first)"

# The record-ref preflight. The GATE ORDER IS UNCHANGED: this block stays where
# it was, between the dev sync check and the sensitivity scan, and only its BODY
# moved (CLAUDE.md forbids reordering the gates without saying why; nothing is
# reordered here).
#
# The body now lives in scripts/record_ref.sh, which the pipeline's advance step
# and the manual step 6 below also call, so ONE definition site decides what the
# record ref is and how it moves. Three copies of this rule existed before and
# two of them drifted: the pipeline moved origin only, this preflight read the
# LOCAL branch, and deployment 36 died on the mismatch.
#
# `check` reads origin as the authority. For the shared `deployed` that means
# the ancestor-of-dev test stays armed and still REFUSES, and an unreachable
# origin refuses too, because discovery fails closed. A stale LOCAL copy is a
# WARNING, not a refusal: no check reads it any more, and the advance re-points
# it, so dying on it would only reproduce deployment 36. `check` also exempts an
# objective-scoped record ref from the ancestor test deliberately, prints the
# local and the remote value, and emits PAYLOAD_BASE on stdout only when it
# passes.
PAYLOAD_BASE="$("$REPO_ROOT/scripts/record_ref.sh" check "$DEPLOYED_BRANCH" "$INTEGRATION_BRANCH")" || \
  die "record-ref preflight failed for $DEPLOYED_BRANCH"
[[ -n "$PAYLOAD_BASE" ]] || die "record-ref preflight produced no payload base for $DEPLOYED_BRANCH"
ok "$INTEGRATION_BRANCH clean & synced; $DEPLOYED_BRANCH checked against origin (payload base $PAYLOAD_BASE)"

# A final on a prod target fast-forwards main, so main must already be an ancestor of
# dev. Refusing here, before the tag, leaves no tag and no release behind when main
# has diverged. The check reads origin, the authority.
if [[ "$RELEASE_ENV" == "prod" ]]; then
  git fetch --quiet origin "+refs/heads/$PROD_BRANCH:refs/remotes/origin/$PROD_BRANCH" || \
    die "cannot fetch $PROD_BRANCH from origin; a final fast-forwards it"
  git merge-base --is-ancestor "origin/$PROD_BRANCH" "$INTEGRATION_BRANCH" || \
    die "origin/$PROD_BRANCH is not an ancestor of $INTEGRATION_BRANCH, so $VERSION could not fast-forward it. Merge $PROD_BRANCH into $INTEGRATION_BRANCH first."
  ok "$PROD_BRANCH is an ancestor of $INTEGRATION_BRANCH: $VERSION can fast-forward it"
fi

# ---- Sensitivity scan: this is a PUBLIC repo ------------------------------
# Deterministic, fail-closed floor over the exact payload being deployed
# (every added line since the last shipped point). High-
# precision secret patterns only, so it does not false-positive on commit SHAs,
# pinned action SHAs, or the public OIDC identity URL. Internal identifiers (lab
# machine names, account ids, IP address literals) are covered by the leak gate
# in section 2, which reads the whole tree. Everything else that needs judgment
# (org and customer names, OSIDs, context-dependent leaks) is the skill's
# reasoning audit, NOT this gate. The layers are intentional: neither the floor
# below nor the leak gate can be bypassed.
step "Sensitivity scan (public repo, ${PAYLOAD_BASE}..${INTEGRATION_BRANCH})"
# A diff or a scan that fails stops the release: it says nothing about the content.
PAYLOAD_DIFF="$(git diff "$PAYLOAD_BASE..$INTEGRATION_BRANCH" -- .)" || die "the sensitivity scan could not read $PAYLOAD_BASE..$INTEGRATION_BRANCH"
ADDED_LINES="$(printf '%s\n' "$PAYLOAD_DIFF" | LC_ALL=C grep -a '^+' | LC_ALL=C grep -a -v '^+++' || true)"
# Provider token prefixes, cloud keys, and PEM private-key headers: near-zero
# false-positive rate. Plus quoted credential assignments (quotes required so
# prose like `password: POSTGRES_PASSWORD` does not trip it).
# The quoted-assignment branch below matches `key: "value"`. A value that is a
# bare SCREAMING_SNAKE identifier (an env var NAME) or a run of lowercase words
# joined by hyphens (a test placeholder) cannot be a credential, so it is
# filtered out here exactly as scripts/leakcheck.py 1.0.1 filters it. Without
# that filter this floor fires on leakcheck.py's OWN comment, which documents
# the two shapes as literal examples. The provider token prefixes, the cloud key
# id and the PEM header are NEVER filtered: the filter reads the
# quoted-assignment branch alone.
read -r -d '' PLACEHOLDER_FILTER <<'PYFILTER' || true
import re, sys

# A byte that is not UTF-8 must not stop the scan.
sys.stdin.reconfigure(encoding="utf-8", errors="replace")
sys.stdout.reconfigure(encoding="utf-8", errors="replace")

CREDENTIAL = re.compile(
    r"(gh[pousr]_[A-Za-z0-9]{20,})"
    r"|(github_pat_[A-Za-z0-9_]{20,})"
    r"|(runos_(?:pat|key)_[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\.[A-Za-z0-9_-]{43})"
    r"|(runos_pat_[ABCDEFGHJKLMNPQRSTUVWXYZabcdefghjkmnpqrstuvwxyz23456789]{10}\.[ABCDEFGHJKLMNPQRSTUVWXYZabcdefghjkmnpqrstuvwxyz23456789]{32})"
    r"|(runos_ntk_[ABCDEFGHJKLMNPQRSTUVWXYZabcdefghjkmnpqrstuvwxyz23456789]{10}\.[ABCDEFGHJKLMNPQRSTUVWXYZabcdefghjkmnpqrstuvwxyz23456789]{32})"
    r"|(runos_vpn_[a-z0-9]+\.[ABCDEFGHJKLMNPQRSTUVWXYZabcdefghjkmnpqrstuvwxyz23456789]{32})"
    r"|(rk_[A-Za-z0-9_-]{43})"
    r"|(xox[baprs]-[A-Za-z0-9-]{10,})"
    r"|(AKIA[0-9A-Z]{16})"
    r"|(-----BEGIN [A-Z ]*PRIVATE KEY-----)"
    r"|((api[_-]?key|secret|password|passwd|token|bearer)[\"' ]*[:=][\"' ]*[\"'][A-Za-z0-9/+_.=-]{16,}[\"'])",
    re.IGNORECASE,
)
QUOTED_VALUE = re.compile(r"[\"']([A-Za-z0-9/+_.=-]{16,})[\"']\s*$")
NOT_A_SECRET_VALUE = re.compile(r"^(?:[A-Z][A-Z0-9]*(?:_[A-Z0-9]+)+|[a-z]+(?:-[a-z]+)+)$")

for number, line in enumerate(sys.stdin, 1):
    for match in CREDENTIAL.finditer(line):
        value = QUOTED_VALUE.search(match.group(0))
        if value and NOT_A_SECRET_VALUE.match(value.group(1)):
            continue
        sys.stdout.write("%d:%s" % (number, line if line.endswith("\n") else line + "\n"))
        break
PYFILTER
SECRET_HITS="$(printf '%s\n' "$ADDED_LINES" | python3 -c "$PLACEHOLDER_FILTER")" \
  || die "the sensitivity scan did not finish, so $PAYLOAD_BASE..$INTEGRATION_BRANCH is not known to be clean"
if [[ -n "$SECRET_HITS" ]]; then
  warn "secret-shaped content in the deploy payload ($PAYLOAD_BASE..$INTEGRATION_BRANCH):"
  printf '%s\n' "$SECRET_HITS" | head -20 >&2
  die "sensitivity scan failed (public repo): remove the above before releasing (or, if a confirmed false positive, narrow it in scripts/release.sh)"
fi
ok "no secret-shaped content in release payload"

# =============================================================================
# 2. Code gates (run against the source tree that will be released)
# =============================================================================
ORIGINAL_BRANCH="$(git rev-parse --abbrev-ref HEAD)"
git checkout --quiet "$INTEGRATION_BRANCH"

# The leak gate reads the branch being released, so the gates run after the checkout.
run_code_gates

if [[ "$CHECK_ONLY" == "true" ]]; then
  git checkout --quiet "$ORIGINAL_BRANCH"
  printf "${GREEN}All gates passed.${NC} --check mode: stopping before tag/push.\n"
  exit 0
fi

# =============================================================================
# 3. Deploy: tag the dev commit and push (the record moves in step 6)
# =============================================================================
step "Deploy: tag $VERSION on $INTEGRATION_BRANCH"
git checkout --quiet "$INTEGRATION_BRANCH"
RELEASE_SHA="$(git rev-parse --short HEAD)"
git tag "$VERSION"
git push --quiet origin "$INTEGRATION_BRANCH"
git push --quiet origin "$VERSION"
ok "tagged $VERSION at $RELEASE_SHA, pushed $INTEGRATION_BRANCH + tag (the record moves in step 6)"

# =============================================================================
# 4. Watch the Release workflow run for this tag
# =============================================================================
step "Waiting for Release workflow run for $VERSION"
RUN_ID=""
waited=0
while [[ -z "$RUN_ID" && $waited -lt 60 ]]; do
  RUN_ID="$(gh run list --workflow="$RELEASE_WORKFLOW" --limit 15 \
    --json databaseId,headBranch,event \
    -q "[.[] | select(.headBranch==\"$VERSION\" and .event==\"push\")][0].databaseId" 2>/dev/null || true)"
  [[ -n "$RUN_ID" ]] && break
  sleep "$CI_POLL_SECONDS"; waited=$((waited + CI_POLL_SECONDS))
done
[[ -n "$RUN_ID" ]] || die "could not find a Release run for $VERSION (check: gh run list --workflow=$RELEASE_WORKFLOW)"
ok "run $RUN_ID"

if ! gh run watch "$RUN_ID" --exit-status >/dev/null 2>&1; then
  die "Release workflow run $RUN_ID failed (inspect: gh run view $RUN_ID --log-failed)"
fi
ok "Release workflow succeeded"

# =============================================================================
# 5. Verify build-provenance attestation on a published asset
# =============================================================================
step "Verifying attestation on $ATTEST_ASSET"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
gh release download "$VERSION" --repo "$NWO" --pattern "$ATTEST_ASSET" --dir "$TMP" --clobber \
  || die "could not download $ATTEST_ASSET from release $VERSION"

EXPECTED_SAN="https://github.com/$NWO/.github/workflows/$RELEASE_WORKFLOW@refs/tags/$VERSION"
ACTUAL_SAN="$(gh attestation verify "$TMP/$ATTEST_ASSET" --repo "$NWO" --format json 2>/dev/null \
  | python3 -c 'import json,sys; d=json.load(sys.stdin); print(d[0]["verificationResult"]["signature"]["certificate"].get("subjectAlternativeName",""))' 2>/dev/null || true)"

[[ -n "$ACTUAL_SAN" ]] || die "attestation verification returned no signer identity"
[[ "$ACTUAL_SAN" == "$EXPECTED_SAN" ]] || \
  die "attestation identity mismatch: expected '$EXPECTED_SAN', got '$ACTUAL_SAN'"
ok "attestation bound to $ACTUAL_SAN"

# =============================================================================
# 6. Record: advance `deployed`, and for a final fast-forward `main`
# =============================================================================
step "Recording the release ($RELEASE_ENV record: $RECORD_BRANCH)"
# The SAME record the pipeline runs, from the SAME file, so the manual flow and
# the pipeline can no longer disagree about which ref is authoritative. A candidate
# advances `deployed` with a lease that states the value it expects to replace,
# then moves the local copy AND the remote-tracking ref, and asserts the two agree.
# A final on a prod target also fast-forwards main to the commit its tag names, with
# no lease and no force, and prints main_before, main_after and main_equals_final.
"$REPO_ROOT/scripts/record_ref.sh" record "$VERSION" "$RELEASE_ENV" "$INTEGRATION_BRANCH" "$RECORD_BRANCH" \
  || die "the release is published but the record did not move; fix the branch named above and run: scripts/record_ref.sh record $VERSION $RELEASE_ENV $INTEGRATION_BRANCH $RECORD_BRANCH"
ok "recorded $VERSION at $RELEASE_SHA on $RECORD_BRANCH"

# =============================================================================
# Done
# =============================================================================
printf "\n${GREEN}Deployed %s${NC} (tagged on %s at %s; recorded on %s)\n" \
  "$VERSION" "$INTEGRATION_BRANCH" "$RELEASE_SHA" "$RECORD_BRANCH"
printf "${GRAY}Release: $(gh release view "$VERSION" --repo "$NWO" --json url -q .url 2>/dev/null)${NC}\n"
warn "The installer refuses $VERSION until its digests are in the release registry. A Foreman pipeline registers them. After a release by hand, run in the Foreman repo, first with --dry-run: npm run cli-registry -- register $VERSION"
