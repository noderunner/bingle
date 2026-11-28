#!/bin/bash
# CI's go test: keeps the -json event stream in $1 (uploaded as an artifact) and
# prints what a plain `go test` would have: every package-level line (ok, FAIL,
# PASS, build errors) and the whole output of each test that failed. The exit
# status is go test's own.
# Usage: bash scripts/ci-gotest.sh <file.json> <go test arguments...>
file=$1
shift
go test -json "$@" >"$file"
status=$?
jq -j -n -R '
  [inputs | fromjson? | select(.Action != null)] as $ev
  | ($ev | map(select(.Action == "fail" and .Test != null) | .Package + " " + .Test)
         | map({(.): true}) | add // {}) as $failed
  | $ev[] | select(.Action == "output")
  | select(.Test == null or $failed[.Package + " " + .Test]) | .Output' "$file"
exit $status
