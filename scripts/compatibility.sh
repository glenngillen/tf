#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-only

set -eu

engine=${1:-}
case "$engine" in
  terraform|tofu) ;;
  *) echo "usage: $0 <terraform|tofu>" >&2; exit 2 ;;
esac

repo_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
tf_binary=${TF_BINARY:-"$repo_dir/dist/tf"}
fixture_dir="$repo_dir/internal/cli/testdata/basic"
work_dir=$(mktemp -d "${TMPDIR:-/tmp}/tf-compat.XXXXXX")

cleanup() {
  case "$work_dir" in
    "${TMPDIR:-/tmp}"/tf-compat.*) rm -rf -- "$work_dir" ;;
  esac
}
trap cleanup EXIT HUP INT TERM

cp "$fixture_dir/main.tf" "$work_dir/main.tf"

run_tf() {
  "$tf_binary" "--engine=$engine" --ui=raw "$@"
}

echo "Testing $($engine version | head -n 1)"

cd "$work_dir"
run_tf init -backend=false -input=false >/dev/null

run_tf plan -input=false -lock=false -detailed-exitcode -out=fixture.plan -json >plan.events.json || status=$?
status=${status:-0}
if [ "$status" -ne 2 ]; then
  echo "expected plan exit code 2, got $status" >&2
  exit 1
fi
grep -q '"type"' plan.events.json

run_tf show -json fixture.plan >plan.json
grep -q '"format_version"' plan.json
grep -q '"terraform_data.example"' plan.json
if grep -q 'not-a-real-secret' plan.events.json; then
  echo "sensitive output leaked in plan event stream" >&2
  exit 1
fi

run_tf apply -input=false -auto-approve fixture.plan >/dev/null
run_tf output -raw fixture_value | grep -q '^tf integration fixture$'

run_tf plan -input=false -lock=false -detailed-exitcode -json >no-change.events.json
grep -q '"type"' no-change.events.json
if grep -q 'not-a-real-secret' no-change.events.json; then
  echo "sensitive output leaked in no-change event stream" >&2
  exit 1
fi

echo "$engine compatibility checks passed"
