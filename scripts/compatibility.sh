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

# Enhanced orchestration (non-interactive, forced with --ui=enhanced). These
# exercise tf's own plan/apply orchestration rather than the raw proxy. They do
# not certify interactive keyboard review, which needs a real terminal.
run_enhanced() {
  "$tf_binary" "--engine=$engine" --ui=enhanced "$@"
}
expect_fail() {
  if "$@"; then
    echo "expected failure: $*" >&2
    exit 1
  fi
}

echo "check: tf-version"
"$tf_binary" --tf-version | grep -q '^tf '
TF_ENGINE=tf-compat-missing-engine "$tf_binary" --tf-version >/dev/null

echo "check: enhanced no-change plan"
run_enhanced plan -input=false -lock=false -detailed-exitcode >enhanced-no-change.txt
if grep -q 'not-a-real-secret' enhanced-no-change.txt; then
  echo "sensitive output leaked in enhanced no-change plan" >&2
  exit 1
fi

echo "check: enhanced plan exit code 2"
status=0
run_enhanced plan -input=false -lock=false -replace=terraform_data.example -detailed-exitcode >enhanced-plan.txt || status=$?
if [ "$status" -ne 2 ]; then
  echo "expected enhanced plan exit code 2, got $status" >&2
  exit 1
fi
grep -q 'terraform_data.example' enhanced-plan.txt
if grep -q 'not-a-real-secret' enhanced-plan.txt; then
  echo "sensitive output leaked in enhanced plan" >&2
  exit 1
fi
if ls "${TMPDIR:-/tmp}"/tf-plan-* >/dev/null 2>&1; then
  echo "managed plan artifact was not cleaned up" >&2
  exit 1
fi

echo "check: subcommand detection"
# A value named like a subcommand must not trigger enhanced planning.
run_enhanced state list plan >state-list.txt 2>&1 || true
if grep -q 'Planned changes' state-list.txt; then
  echo "argument value 'plan' was treated as the plan subcommand" >&2
  exit 1
fi

echo "check: unapproved apply"
# Without approval a non-interactive enhanced apply must not change anything.
resource_id() {
  run_tf output -raw fixture_id
}
before=$(resource_id)
[ -n "$before" ]
run_enhanced apply -input=false -lock=false -replace=terraform_data.example >enhanced-unapproved.txt
if [ "$(resource_id)" != "$before" ]; then
  echo "non-interactive enhanced apply changed infrastructure without approval" >&2
  exit 1
fi

echo "check: approved apply with trailing -var-file"
# A trailing option value (-var-file FILE) is not a saved plan.
: >extra.tfvars
status=0
run_enhanced apply -input=false -lock=false -auto-approve -replace=terraform_data.example -var-file extra.tfvars >enhanced-apply.txt 2>&1 || status=$?
if [ "$status" -ne 0 ] || ! grep -q 'Apply complete' enhanced-apply.txt || ! grep -q 'completed successfully' enhanced-apply.txt; then
  echo "approved enhanced apply failed (exit $status):" >&2
  cat enhanced-apply.txt >&2
  exit 1
fi
if [ "$(resource_id)" = "$before" ]; then
  echo "approved enhanced apply did not replace the resource" >&2
  exit 1
fi

echo "check: missing saved plan"
# An explicitly supplied plan that does not exist fails without re-planning.
expect_fail run_enhanced apply -input=false missing.tfplan >missing-plan.txt 2>&1
grep -q 'inspect saved plan missing.tfplan' missing-plan.txt
if grep -q 'Apply complete' missing-plan.txt; then
  echo "missing saved plan was replaced by a generated plan" >&2
  exit 1
fi

echo "check: unknown flag fallback"
# Unclassified apply flags fall back to the native engine UI.
expect_fail run_enhanced apply -tf-compat-unknown-flag >unknown-flag.txt 2>&1
grep -q 'not yet classified for enhanced apply' unknown-flag.txt

echo "check: failure diagnostics"
# Failure diagnostics reach the user.
printf 'resource "terraform_data" "broken" {\n  input = var.undefined\n}\n' >broken.tf
expect_fail run_enhanced plan -input=false -lock=false >broken-plan.txt 2>&1
grep -qi 'undeclared\|reference to undeclared' broken-plan.txt
rm -f broken.tf

echo "$engine compatibility checks passed"
