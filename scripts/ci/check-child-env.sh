#!/usr/bin/env bash
# check-child-env.sh — every process the harness starts takes its
# environment from core/childenv (R2, 2026-12-05 sweep).
#
# In a Kenaz workbench the served harness starts with per-session secrets in
# its environment (host auth-broker token and access token, Kenaz session
# token, served bearer token). core/childenv removes them from every child's
# environment; the served entry points also unset them from the process
# itself. This gate fails when a spawn site under core/ or cmd/ does not set
# exec.Cmd.Env from core/childenv, when os.Environ() is called outside
# core/childenv, or when a low-level process start (os.StartProcess,
# syscall.Exec / ForkExec) appears. See scripts/ci/cmd/checkchildenv for the
# exact rules and their limits.
#
# Planted-violation proof: scripts/ci/gates_can_fail_test.go cases
# child-env/unfiltered-exec-command and child-env/raw-os-environ.
#
# Usage: bash scripts/ci/check-child-env.sh (from anywhere).

set -euo pipefail

source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/lib/ci-gate.sh"

GATE="[child-env]"
ci_require_dir core "$GATE"
ci_require_dir cmd "$GATE"
ci_require_dir core/childenv "$GATE"

BIN_DIR="$(mktemp -d)"
trap 'rm -rf "$BIN_DIR"' EXIT
if ! go build -o "$BIN_DIR/checkchildenv" ./scripts/ci/cmd/checkchildenv/; then
  echo "${GATE} FAIL: checkchildenv failed to build." >&2
  exit 1
fi
set +e
"$BIN_DIR/checkchildenv"
rc=$?
set -e
if [[ $rc -ne 0 ]]; then
  echo "${GATE} FAIL (exit ${rc})." >&2
  exit 1
fi
