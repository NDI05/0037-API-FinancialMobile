#!/usr/bin/env bash
# Isolated failure-matrix harness for scripts/deploy/release-pair.sh.
#
# Every case runs in a throwaway sandbox: a fake /opt/pam-api tree plus stub
# systemctl, curl, sudo and sha256sum binaries. Nothing here touches the UAT
# host, systemd, /opt, or the network.
#
# Usage:
#   bash scripts/deploy/test-release-pair.sh
#   KEEP_SANDBOX=1 bash scripts/deploy/test-release-pair.sh   # keep the tree
#
# Exit 0 only when every assertion passes.
set -uo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
RELEASE_SCRIPT="$ROOT/scripts/deploy/release-pair.sh"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/pam-release-pair.XXXXXX")"
TOTAL=0
FAILED=0
CASES=0

cleanup() {
  if [ "${KEEP_SANDBOX:-0}" = "1" ]; then
    echo "sandbox_kept=$WORK"
  else
    rm -rf "$WORK"
  fi
}
trap cleanup EXIT

pass() {
  TOTAL=$((TOTAL + 1))
  printf 'PASS  %s\n' "$1"
}

fail() {
  TOTAL=$((TOTAL + 1))
  FAILED=$((FAILED + 1))
  printf 'FAIL  %s\n' "$1" >&2
}

check_eq() { # description expected actual
  if [ "$2" = "$3" ]; then
    pass "$1"
  else
    fail "$1 (expected [$2], got [$3])"
  fi
}

check_true() { # description command...
  desc="$1"
  shift
  if "$@" >/dev/null 2>&1; then
    pass "$desc"
  else
    fail "$desc"
  fi
}

check_contains() { # description file needle
  if grep -Fq "$3" "$2" 2>/dev/null; then
    pass "$1"
  else
    fail "$1 (missing [$3] in $2)"
  fi
}

new_sandbox() { # name
  SB="$WORK/$1"
  mkdir -p "$SB/opt/pam-api/releases" "$SB/bin" "$SB/state" "$SB/incoming"
  printf 'old-api-%s\n' "$1" >"$SB/opt/pam-api/pam-api"
  printf 'old-sweep-%s\n' "$1" >"$SB/opt/pam-api/pam-sweep"
  printf 'new-api-%s\n' "$1" >"$SB/incoming/pam-api"
  printf 'new-sweep-%s\n' "$1" >"$SB/incoming/pam-sweep"
  chmod 0755 "$SB/opt/pam-api/pam-api" "$SB/opt/pam-api/pam-sweep" \
    "$SB/incoming/pam-api" "$SB/incoming/pam-sweep"

  cat >"$SB/bin/sha256sum" <<'STUB'
#!/bin/sh
# macOS has shasum, the Linux host has sha256sum. Same output format.
if command -v shasum >/dev/null 2>&1; then
  exec shasum -a 256 "$@"
fi
exec /usr/bin/sha256sum "$@"
STUB

  cat >"$SB/bin/curl" <<'STUB'
#!/bin/sh
STATE_DIR="$(cd "$(dirname "$0")/../state" && pwd)"
count=0
[ -f "$STATE_DIR/curl.count" ] && count="$(cat "$STATE_DIR/curl.count")"
count=$((count + 1))
echo "$count" >"$STATE_DIR/curl.count"
if [ "$count" -le "${CURL_FAIL_FIRST:-0}" ]; then
  exit 7
fi
exit 0
STUB

  cat >"$SB/bin/systemctl" <<'STUB'
#!/bin/sh
STATE_DIR="$(cd "$(dirname "$0")/../state" && pwd)"
echo "systemctl $*" >>"$STATE_DIR/systemctl.log"
if [ "${1:-}" = "restart" ]; then
  count=0
  [ -f "$STATE_DIR/restart.count" ] && count="$(cat "$STATE_DIR/restart.count")"
  count=$((count + 1))
  echo "$count" >"$STATE_DIR/restart.count"
  if [ "${FAIL_RESTART_ALWAYS:-0}" = "1" ]; then
    exit 1
  fi
  if [ "${FAIL_RESTART_FIRST:-0}" = "1" ] && [ "$count" -eq 1 ]; then
    exit 1
  fi
  if [ "${CORRUPT_API_ON_RESTART:-0}" = "1" ] && [ ! -f "$STATE_DIR/corrupt.used" ] &&
    [ -f "$PAM_APP_DIR/pam-api" ]; then
    printf 'corrupted-after-install\n' >>"$PAM_APP_DIR/pam-api"
    : >"$STATE_DIR/corrupt.used"
  fi
fi
exit 0
STUB

  cat >"$SB/bin/fake-sudo" <<'STUB'
#!/bin/sh
STATE_DIR="$(cd "$(dirname "$0")/../state" && pwd)"
echo "sudo $*" >>"$STATE_DIR/sudo.log"
if [ -n "${FAIL_SUBSTR:-}" ] && [ ! -f "$STATE_DIR/fail.used" ]; then
  case "$*" in
    *"$FAIL_SUBSTR"*)
      : >"$STATE_DIR/fail.used"
      echo "injected_sudo_failure: $*" >&2
      exit 1
      ;;
  esac
fi
exec "$@"
STUB

  chmod 0755 "$SB/bin/sha256sum" "$SB/bin/curl" "$SB/bin/systemctl" "$SB/bin/fake-sudo"
}

sha_path() {
  if command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  else
    sha256sum "$1" | awk '{print $1}'
  fi
}

run_release() { # case_name extra_env...
  name="$1"
  shift
  api_sha="$(sha_path "$SB/incoming/pam-api")"
  sweep_sha="$(sha_path "$SB/incoming/pam-sweep")"
  set +e
  env \
    PAM_APP_DIR="$SB/opt/pam-api" \
    PAM_SERVICE=pam-api \
    RELEASE_ID="$name" \
    API_SHA256="${CASE_API_SHA:-$api_sha}" \
    SWEEP_SHA256="$sweep_sha" \
    STAGED_API="$SB/incoming/pam-api" \
    STAGED_SWEEP="$SB/incoming/pam-sweep" \
    SUDO="$SB/bin/fake-sudo" \
    READY_URL="http://127.0.0.1:8080/readyz" \
    READY_ATTEMPTS="${CASE_READY_ATTEMPTS:-2}" \
    READY_RETRY_DELAY=0 \
    PATH="$SB/bin:$PATH" \
    "$@" \
    bash "$RELEASE_SCRIPT" >"$SB/out.log" 2>&1
  STATUS=$?
  set -u
}

assert_active() { # description api_content sweep_content
  check_eq "$1 api" "$2" "$(cat "$SB/opt/pam-api/pam-api" 2>/dev/null)"
  check_eq "$1 sweep" "$3" "$(cat "$SB/opt/pam-api/pam-sweep" 2>/dev/null)"
}

assert_meta_state() { # description expected
  check_contains "$1 meta" "$SB/opt/pam-api/releases/$CASE/release.env" "STATE=$2"
}

# --- 1. Success: pair installed, backups removed, stale .prev ignored. ------
CASE="success"
new_sandbox "$CASE"
printf 'stale-prev-from-older-deploy\n' >"$SB/opt/pam-api/pam-api.prev"
CASE_API_SHA="" CASE_READY_ATTEMPTS="" run_release "$CASE"
check_eq "success exit" "0" "$STATUS"
assert_active "success" "new-api-success" "new-sweep-success"
check_contains "success log" "$SB/out.log" "release_pair_ok"
check_contains "success log stale prev" "$SB/out.log" "legacy_prev_present=1"
check_contains "success state" "$SB/opt/pam-api/releases/$CASE/release.env" "STATE=committed"
check_true "success backup removed" test ! -e "$SB/opt/pam-api/releases/$CASE/backup/pam-api"
check_true "success stale .prev untouched" test -f "$SB/opt/pam-api/pam-api.prev"

# --- 2. First install: no sweep yet, no .prev, no failure. ------------------
CASE="first_install"
new_sandbox "$CASE"
rm -f "$SB/opt/pam-api/pam-sweep"
CASE_API_SHA="" CASE_READY_ATTEMPTS="" run_release "$CASE"
check_eq "first install exit" "0" "$STATUS"
check_eq "first install api" "new-api-first_install" "$(cat "$SB/opt/pam-api/pam-api")"
check_eq "first install sweep" "new-sweep-first_install" "$(cat "$SB/opt/pam-api/pam-sweep")"
check_contains "first install log" "$SB/out.log" "sweep_existed=0"
check_contains "first install state" "$SB/opt/pam-api/releases/$CASE/release.env" "STATE=committed"
check_true "first install no .prev" test ! -e "$SB/opt/pam-api/pam-sweep.prev"

# --- 3. API install failure -> both restored. -------------------------------
CASE="api_install_failed"
new_sandbox "$CASE"
CASE_API_SHA="" CASE_READY_ATTEMPTS="" run_release "$CASE" FAIL_SUBSTR="staged/pam-api"
check_eq "api install failure exit" "3" "$STATUS"
assert_active "api install failure rolled back" "old-api-api_install_failed" "old-sweep-api_install_failed"
check_contains "api install failure reason" "$SB/out.log" "deploy_failed reason=api_install_failed"
check_contains "api install failure rollback" "$SB/out.log" "rollback_ok"
assert_meta_state "api install failure" "rolled_back"

# --- 4. Sweep install failure after API swap -> both restored. --------------
CASE="sweep_install_failed"
new_sandbox "$CASE"
CASE_API_SHA="" CASE_READY_ATTEMPTS="" run_release "$CASE" FAIL_SUBSTR="staged/pam-sweep"
check_eq "sweep install failure exit" "3" "$STATUS"
assert_active "sweep install failure rolled back" "old-api-sweep_install_failed" "old-sweep-sweep_install_failed"
check_contains "sweep install failure reason" "$SB/out.log" "deploy_failed reason=sweep_install_failed"
check_contains "sweep install failure rollback" "$SB/out.log" "rollback_ok"
assert_meta_state "sweep install failure" "rolled_back"

# --- 5. Restart failure -> both restored. -----------------------------------
CASE="restart_failed"
new_sandbox "$CASE"
CASE_API_SHA="" CASE_READY_ATTEMPTS="" run_release "$CASE" FAIL_RESTART_FIRST=1
check_eq "restart failure exit" "3" "$STATUS"
assert_active "restart failure rolled back" "old-api-restart_failed" "old-sweep-restart_failed"
check_contains "restart failure reason" "$SB/out.log" "deploy_failed reason=restart_failed"
check_contains "restart failure rollback readiness" "$SB/out.log" "readiness=ok"
assert_meta_state "restart failure" "rolled_back"

# --- 6. Readiness failure -> both restored, readiness verified. -------------
CASE="readiness_failed"
new_sandbox "$CASE"
CASE_API_SHA="" CASE_READY_ATTEMPTS="2" run_release "$CASE" CURL_FAIL_FIRST=2
check_eq "readiness failure exit" "3" "$STATUS"
assert_active "readiness failure rolled back" "old-api-readiness_failed" "old-sweep-readiness_failed"
check_contains "readiness failure reason" "$SB/out.log" "deploy_failed reason=readiness_failed"
check_contains "readiness failure rollback" "$SB/out.log" "rollback_ok reason=readiness_failed"
assert_meta_state "readiness failure" "rolled_back"

# --- 7. Post-install checksum mismatch -> rollback. -------------------------
CASE="checksum_mismatch"
new_sandbox "$CASE"
CASE_API_SHA="" CASE_READY_ATTEMPTS="" run_release "$CASE" CORRUPT_API_ON_RESTART=1
check_eq "checksum mismatch exit" "3" "$STATUS"
assert_active "checksum mismatch rolled back" "old-api-checksum_mismatch" "old-sweep-checksum_mismatch"
check_contains "checksum mismatch reason" "$SB/out.log" "deploy_failed reason=post_install_api_checksum_mismatch"
check_contains "checksum mismatch rollback" "$SB/out.log" "rollback_ok reason=post_install_api_checksum_mismatch"
assert_meta_state "checksum mismatch" "rolled_back"

# --- 8. Preflight checksum mismatch -> untouched, exit 2. -------------------
CASE="preflight_mismatch"
new_sandbox "$CASE"
CASE_API_SHA="0000000000000000000000000000000000000000000000000000000000000000"
CASE_READY_ATTEMPTS="" run_release "$CASE"
CASE_API_SHA=""
check_eq "preflight mismatch exit" "2" "$STATUS"
assert_active "preflight mismatch untouched" "old-api-preflight_mismatch" "old-sweep-preflight_mismatch"
check_contains "preflight mismatch reason" "$SB/out.log" "preflight_failed reason=staged_api_checksum_mismatch"
check_true "preflight mismatch no release dir" test ! -d "$SB/opt/pam-api/releases/$CASE"

# --- 9. First install + sweep failure -> sweep stays absent. ----------------
CASE="first_install_sweep_failed"
new_sandbox "$CASE"
rm -f "$SB/opt/pam-api/pam-sweep"
CASE_API_SHA="" CASE_READY_ATTEMPTS="" run_release "$CASE" FAIL_SUBSTR="staged/pam-sweep"
check_eq "first install sweep failure exit" "3" "$STATUS"
check_eq "first install sweep failure api" "old-api-first_install_sweep_failed" "$(cat "$SB/opt/pam-api/pam-api")"
check_true "first install sweep failure sweep absent" test ! -e "$SB/opt/pam-api/pam-sweep"
check_contains "first install sweep failure rollback" "$SB/out.log" "rollback_ok"
assert_meta_state "first install sweep failure" "rolled_back"

# --- 10. Rollback itself fails -> exit 4 and explicit state. ----------------
CASE="rollback_failed"
new_sandbox "$CASE"
CASE_API_SHA="" CASE_READY_ATTEMPTS="" run_release "$CASE" FAIL_RESTART_ALWAYS=1
check_eq "rollback failure exit" "4" "$STATUS"
check_contains "rollback failure log" "$SB/out.log" "rollback_failed reason=restart_failed"
assert_meta_state "rollback failure" "rollback_failed"

# ---------------------------------------------------------------------------
CASES=10
printf '\nSUMMARY cases=%d assertions=%d failed=%d\n' "$CASES" "$TOTAL" "$FAILED"
if [ "$FAILED" -ne 0 ]; then
  echo "RESULT FAIL" >&2
  exit 1
fi
echo "RESULT PASS"
