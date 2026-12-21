#!/bin/bash
# CI's go test: keeps the -json event stream in $1 (uploaded as an artifact) and
# prints what a plain `go test` would have: each package-level line (ok, FAIL,
# PASS) as it arrives, build errors, any line that is not JSON as it is, and, once
# the run ends, the whole output of each test that failed. go test's stderr goes
# to the log as it always did, and the exit status is go test's own.
# Usage: bash scripts/ci-gotest.sh <file.json> <go test arguments...>
set -o pipefail
file=$1
shift
# The garbage collector runs at four times the live heap in place of once, which takes a fifth
# off the processor's time and stays far within a runner's memory. The lint job runs go vet,
# over every package and in full, so it is not run again here.
export GOGC=${GOGC:-400}
go test -vet=off -json "$@" | tee "$file" | jq --unbuffered -j -R '
  (try fromjson catch null) as $e
  | if $e == null then . + "\n"
    elif ($e.Action == "output" and $e.Test == null) or $e.Action == "build-output" then $e.Output
    else empty end'
status=${PIPESTATUS[0]}
jq -j -n -R '
  [inputs | fromjson? | select(.Action != null)] as $ev
  | ($ev | map(select(.Action == "fail" and .Test != null) | .Package + " " + .Test)
         | map({(.): true}) | add // {}) as $failed
  | $ev[] | select(.Action == "output" and .Test != null)
  | select($failed[.Package + " " + .Test]) | .Output' "$file"
exit $status
