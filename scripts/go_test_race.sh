#!/usr/bin/env bash
#
# The tests with race detection, in parts that can run beside each other.
#
# Usage: scripts/go_test_race.sh --parts                # the names of the parts
#        scripts/go_test_race.sh <part> [go flags]      # runs one part; the flags go to `go test`
#                                                       # no -tags: the list of the tests does not know them
#
# Go stops a package after 10 minutes. ./cmd has the most tests, and with race detection they need much of
# that time on a slow computer. So its tests run in a few parts, and "rest" runs all other packages.
#
# Each part asks Go for the names of the tests and takes the ones whose checksum gives its number. So a new
# test falls into one part by itself. A part fails when a test that it took did not run.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

cmd_parts=4

parts() {
  local number
  for ((number = 1; number <= cmd_parts; number++)); do echo "cmd-$number"; done
  echo rest
}

# tests_of prints the tests of ./cmd that belong to the part with this number.
tests_of() {
  local all name sum
  all="$(scripts/go_test.sh -race -list . ./cmd)" || return 1
  # Text of the test program before the list can hide a name. Without this check no part would run that test.
  if grep -vE '^(Test|Fuzz|Example|Benchmark|ok  )' <<<"$all" >&2; then
    echo "Go printed the lines above with the list of the tests; they are no names of tests" >&2
    return 1
  fi
  all="$(grep -E '^(Test|Fuzz|Example)' <<<"$all")" || return 1
  while read -r name; do
    sum="$(printf '%s' "$name" | cksum)"
    if ((${sum%% *} % cmd_parts + 1 == $1)); then echo "$name"; fi
  done <<<"$all"
}

run_rest() {
  local module packages
  module="$(go list -m)"
  packages="$(go list ./... | grep -vxF "$module/cmd")"
  # shellcheck disable=SC2086 # one argument for each package
  scripts/go_test.sh -v -race "$@" $packages
}

run_cmd() {
  local number="$1" tests missing
  shift
  tests="$(tests_of "$number")"
  if [[ -z "$tests" ]]; then echo "cmd-$number has no tests" >&2; return 1; fi
  log="$(mktemp "${TMPDIR:-/tmp}/go-test-race.XXXXXX")"
  trap 'rm -f -- "$log"' EXIT
  scripts/go_test.sh -v -race "$@" -run "^($(paste -sd '|' - <<<"$tests"))\$" ./cmd 2>&1 | tee "$log"
  # A test can print text without a line end before the line of the next one.
  missing="$(comm -23 <(sort <<<"$tests") <(grep -oE '=== RUN   [^/ ]+$' "$log" | sed 's/^=== RUN   //' | sort -u))"
  if [[ -n "$missing" ]]; then
    printf 'these tests of the part did not run:\n%s\n' "$missing" >&2
    return 1
  fi
  echo "cmd-$number ran $(wc -l <<<"$tests" | tr -d ' ') tests"
}

part="${1:-}"
case "$part" in
  --parts) parts ;;
  rest) shift; run_rest "$@" ;;
  *)
    if [[ -z "$part" ]] || ! parts | grep -qxF -- "$part"; then
      echo "usage: $0 --parts | <part> [go flags]; the parts: $(parts | paste -sd ' ' -)" >&2
      exit 2
    fi
    shift
    run_cmd "${part#cmd-}" "$@"
    ;;
esac
