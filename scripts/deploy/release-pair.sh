#!/usr/bin/env bash
# Finance Mobile release: pam-api and pam-sweep are installed together; pam-privacy
# is staged as an operator binary from the same commit but is never installed as a
# service and never takes part in the service restart or rollback.
#
# Runs on the host. The workflow pipes this file to `bash -s` over SSH only
# after it has verified the local build and the uploaded artifact checksums.
#
# Inputs (environment):
#   RELEASE_ID       [A-Za-z0-9._-]+; unique per attempt, used as release dir name
#   API_SHA256       expected sha256 of the pam-api binary
#   SWEEP_SHA256     expected sha256 of the pam-sweep binary
#   STAGED_API       uploaded pam-api path (e.g. /tmp/pam-release-<id>/pam-api)
#   STAGED_SWEEP     uploaded pam-sweep path
#   PRIVACY_SHA256   expected sha256 of the pam-privacy operator binary
#   STAGED_PRIVACY   uploaded pam-privacy path
#                    Privacy is optional only for older pair-only callers; supply both
#                    values or neither. The deploy workflow always supplies both.
# Optional:
#   PAM_APP_DIR      default /opt/pam-api
#   PAM_SERVICE      default pam-api
#   READY_URL        default http://127.0.0.1:8080/readyz
#   READY_ATTEMPTS   default 20
#   READY_RETRY_DELAY default 1 (seconds)
#   PAM_ENV_FILE     default /etc/pam/pam-api.env (read-only sweep flag check)
#   SWEEP_TIMER_UNIT default pam-deletion-sweep.timer
#   SWEEP_SERVICE_UNIT default pam-deletion-sweep.service
#   SUDO             default "sudo -n"; tests point this at a stub
#
# Exit codes:
#   0 release committed; privacy staged when requested
#   2 preflight failed, active binaries untouched
#   3 release failed, both binaries rolled back and verified
#   4 release failed, rollback did not verify
#   5 pair committed, but privacy staging/verification failed; the pair was
#     deliberately NOT rolled back because privacy is not a running service
#
# Host prerequisite: $PAM_APP_DIR/releases exists and is writable by the deploy
# account. The deploy account needs sudo only for `mv -f` into/out of the two
# active paths and `systemctl restart pam-api`; see
# deploy/free-host/pam-deploy.sudoers and docs/operations/FREE_HOST_DEPLOYMENT.md.
# Privacy staging uses only deploy-owned paths under releases/ and needs no grant.
set -euo pipefail

APP_DIR="${PAM_APP_DIR:-/opt/pam-api}"
SERVICE="${PAM_SERVICE:-pam-api}"
READY_URL="${READY_URL:-http://127.0.0.1:8080/readyz}"
READY_ATTEMPTS="${READY_ATTEMPTS:-20}"
READY_RETRY_DELAY="${READY_RETRY_DELAY:-1}"
SUDO="${SUDO:-sudo -n}"
PAM_ENV_FILE="${PAM_ENV_FILE:-/etc/pam/pam-api.env}"
SWEEP_TIMER_UNIT="${SWEEP_TIMER_UNIT:-pam-deletion-sweep.timer}"
SWEEP_SERVICE_UNIT="${SWEEP_SERVICE_UNIT:-pam-deletion-sweep.service}"

RELEASE_ID="${RELEASE_ID:-}"
API_SHA256="${API_SHA256:-}"
SWEEP_SHA256="${SWEEP_SHA256:-}"
STAGED_API="${STAGED_API:-}"
STAGED_SWEEP="${STAGED_SWEEP:-}"
PRIVACY_SHA256="${PRIVACY_SHA256:-}"
STAGED_PRIVACY="${STAGED_PRIVACY:-}"

preflight_fail() {
  echo "preflight_failed reason=$1" >&2
  exit 2
}

case "$RELEASE_ID" in
  '' | .* | *..* | *[!A-Za-z0-9._-]*) preflight_fail "invalid_release_id" ;;
esac
[ -n "$API_SHA256" ] || preflight_fail "missing_API_SHA256"
[ -n "$SWEEP_SHA256" ] || preflight_fail "missing_SWEEP_SHA256"
[ -n "$STAGED_API" ] || preflight_fail "missing_STAGED_API"
[ -n "$STAGED_SWEEP" ] || preflight_fail "missing_STAGED_SWEEP"

# Privacy is all-or-nothing: a half-supplied operator artifact would make it
# ambiguous whether this release claims a privacy binary.
PRIVACY_REQUESTED=0
if [ -n "$PRIVACY_SHA256" ] || [ -n "$STAGED_PRIVACY" ]; then
  PRIVACY_REQUESTED=1
  [ -n "$PRIVACY_SHA256" ] || preflight_fail "missing_PRIVACY_SHA256"
  [ -n "$STAGED_PRIVACY" ] || preflight_fail "missing_STAGED_PRIVACY"
fi

sha_of() {
  if [ -f "$1" ]; then
    sha256sum "$1" 2>/dev/null | awk '{print $1}' || true
  fi
}

RELEASES_DIR="$APP_DIR/releases"
RELEASE_DIR="$RELEASES_DIR/$RELEASE_ID"
STAGED_DIR="$RELEASE_DIR/staged"
BACKUP_DIR="$RELEASE_DIR/backup"
META="$RELEASE_DIR/release.env"
# pam-privacy is an operator binary, not a service. It is staged only after the
# pair is committed, in a deploy-owned path that needs no new sudo grant. A
# failed/rolled-back release therefore never contains a privacy binary that
# could be mistaken for a committed one.
PRIVACY_DIR="$RELEASE_DIR/operator"
PRIVACY_PATH="$PRIVACY_DIR/pam-privacy"
PRIVACY_STATE="not_requested"
PRIVACY_META_PATH="absent"
if [ "$PRIVACY_REQUESTED" -eq 1 ]; then
  PRIVACY_STATE="not_staged"
fi
# Fixed names keep the sudoers rule free of wildcards. The last quarantined
# copy is overwritten on the next first-install rollback.
QUARANTINE_API="$RELEASES_DIR/pam-api.quarantine"
QUARANTINE_SWEEP="$RELEASES_DIR/pam-sweep.quarantine"

# --- Preflight: nothing active has been touched yet. -------------------------

[ -d "$APP_DIR" ] || preflight_fail "app_dir_missing path=$APP_DIR"
[ -d "$RELEASES_DIR" ] && [ -w "$RELEASES_DIR" ] ||
  preflight_fail "releases_dir_unwritable path=$RELEASES_DIR hint=create_once_owned_by_deploy_user"
[ -f "$STAGED_API" ] && [ -r "$STAGED_API" ] || preflight_fail "staged_api_missing path=$STAGED_API"
[ -f "$STAGED_SWEEP" ] && [ -r "$STAGED_SWEEP" ] || preflight_fail "staged_sweep_missing path=$STAGED_SWEEP"

actual_api="$(sha_of "$STAGED_API")"
[ "$actual_api" = "$API_SHA256" ] ||
  preflight_fail "staged_api_checksum_mismatch expected=$API_SHA256 actual=$actual_api"
actual_sweep="$(sha_of "$STAGED_SWEEP")"
[ "$actual_sweep" = "$SWEEP_SHA256" ] ||
  preflight_fail "staged_sweep_checksum_mismatch expected=$SWEEP_SHA256 actual=$actual_sweep"

if [ "$PRIVACY_REQUESTED" -eq 1 ]; then
  [ -f "$STAGED_PRIVACY" ] && [ -r "$STAGED_PRIVACY" ] ||
    preflight_fail "staged_privacy_missing path=$STAGED_PRIVACY"
  actual_privacy="$(sha_of "$STAGED_PRIVACY")"
  [ "$actual_privacy" = "$PRIVACY_SHA256" ] ||
    preflight_fail "staged_privacy_checksum_mismatch expected=$PRIVACY_SHA256 actual=$actual_privacy"
fi

# The sweep is a destructive schedule. It must be OFF for the whole deploy:
# migration 036 rebuilds deletion_requests while the API restarts, and a timer
# tick would contend for the same database. systemctl is read-only here.
command -v systemctl >/dev/null 2>&1 || preflight_fail "systemctl_missing"
sweep_unit_state() {
  systemctl is-active "$1" 2>/dev/null || true
}
sweep_state_is_active() {
  case "$1" in
    active | activating | reloading | deactivating) return 0 ;;
    *) return 1 ;;
  esac
}
SWEEP_TIMER_STATE="$(sweep_unit_state "$SWEEP_TIMER_UNIT")"
SWEEP_SERVICE_STATE="$(sweep_unit_state "$SWEEP_SERVICE_UNIT")"
if sweep_state_is_active "$SWEEP_TIMER_STATE"; then
  preflight_fail "sweep_timer_active unit=$SWEEP_TIMER_UNIT state=$SWEEP_TIMER_STATE hint=systemctl_disable_now"
fi
if sweep_state_is_active "$SWEEP_SERVICE_STATE"; then
  preflight_fail "sweep_service_active unit=$SWEEP_SERVICE_UNIT state=$SWEEP_SERVICE_STATE"
fi

# The in-process worker is controlled by DELETION_SWEEP_ENABLED in the API env
# file. The deploy account may not be able to read /etc/pam/pam-api.env; in that
# case the operator must confirm the flag out-of-band instead of the deploy
# guessing. A definitively enabled flag blocks the deploy.
SWEEP_ENV_STATE="unreadable"
if [ -r "$PAM_ENV_FILE" ]; then
  # systemd strips quotes; this parser must too, otherwise "true" would be
  # mistaken for an unrecognised value and only warned about.
  sweep_env_value="$(sed -n \
    's/^[[:space:]]*DELETION_SWEEP_ENABLED[[:space:]]*=[[:space:]]*//p' "$PAM_ENV_FILE" |
    tail -n 1 | tr -d '"'\'' ')"
  case "$sweep_env_value" in
    '') SWEEP_ENV_STATE="unset_default_false" ;;
    true | TRUE | True | 1)
      preflight_fail "sweep_env_enabled file=$PAM_ENV_FILE hint=set_DELETION_SWEEP_ENABLED_false"
      ;;
    false | FALSE | False | 0) SWEEP_ENV_STATE="disabled" ;;
    *) SWEEP_ENV_STATE="unknown_value" ;;
  esac
elif [ -e "$PAM_ENV_FILE" ]; then
  SWEEP_ENV_STATE="unreadable"
else
  SWEEP_ENV_STATE="missing"
fi

STARTED_AT="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
umask 022
if ! mkdir -p "$STAGED_DIR" "$BACKUP_DIR"; then
  preflight_fail "release_dir_create_failed path=$RELEASE_DIR"
fi

if ! cp "$STAGED_API" "$STAGED_DIR/pam-api" || ! cp "$STAGED_SWEEP" "$STAGED_DIR/pam-sweep"; then
  preflight_fail "release_dir_copy_failed path=$STAGED_DIR"
fi
if ! chmod 0755 "$STAGED_DIR/pam-api" "$STAGED_DIR/pam-sweep"; then
  preflight_fail "release_dir_chmod_failed path=$STAGED_DIR"
fi

staged_api="$(sha_of "$STAGED_DIR/pam-api")"
[ "$staged_api" = "$API_SHA256" ] ||
  preflight_fail "release_dir_api_checksum_mismatch expected=$API_SHA256 actual=$staged_api"
staged_sweep="$(sha_of "$STAGED_DIR/pam-sweep")"
[ "$staged_sweep" = "$SWEEP_SHA256" ] ||
  preflight_fail "release_dir_sweep_checksum_mismatch expected=$SWEEP_SHA256 actual=$staged_sweep"

# Backups belong to this run only. A pam-api.prev / pam-sweep.prev left by an
# older deployment is reported but never used.
API_EXISTED=0
API_PREVIOUS_SHA="absent"
if [ -f "$APP_DIR/pam-api" ]; then
  API_EXISTED=1
  if ! cp -p "$APP_DIR/pam-api" "$BACKUP_DIR/pam-api" ||
    ! chmod 0755 "$BACKUP_DIR/pam-api"; then
    preflight_fail "backup_api_failed"
  fi
  API_PREVIOUS_SHA="$(sha_of "$BACKUP_DIR/pam-api")"
  active_api_sha="$(sha_of "$APP_DIR/pam-api")"
  [ "$API_PREVIOUS_SHA" = "$active_api_sha" ] ||
    preflight_fail "active_api_backup_mismatch expected=$active_api_sha actual=$API_PREVIOUS_SHA"
fi

SWEEP_EXISTED=0
SWEEP_PREVIOUS_SHA="absent"
if [ -f "$APP_DIR/pam-sweep" ]; then
  SWEEP_EXISTED=1
  if ! cp -p "$APP_DIR/pam-sweep" "$BACKUP_DIR/pam-sweep" ||
    ! chmod 0755 "$BACKUP_DIR/pam-sweep"; then
    preflight_fail "backup_sweep_failed"
  fi
  SWEEP_PREVIOUS_SHA="$(sha_of "$BACKUP_DIR/pam-sweep")"
  active_sweep_sha="$(sha_of "$APP_DIR/pam-sweep")"
  [ "$SWEEP_PREVIOUS_SHA" = "$active_sweep_sha" ] ||
    preflight_fail "active_sweep_backup_mismatch expected=$active_sweep_sha actual=$SWEEP_PREVIOUS_SHA"
fi

LEGACY_PREV_PRESENT=0
for legacy in "$APP_DIR/pam-api.prev" "$APP_DIR/pam-sweep.prev"; do
  if [ -e "$legacy" ]; then
    LEGACY_PREV_PRESENT=1
  fi
done

write_meta() {
  state="$1"
  reason="$2"
  {
    echo "RELEASE_ID=$RELEASE_ID"
    echo "STATE=$state"
    echo "REASON=$reason"
    echo "API_SHA256=$API_SHA256"
    echo "SWEEP_SHA256=$SWEEP_SHA256"
    echo "API_EXISTED=$API_EXISTED"
    echo "API_PREVIOUS_SHA256=$API_PREVIOUS_SHA"
    echo "SWEEP_EXISTED=$SWEEP_EXISTED"
    echo "SWEEP_PREVIOUS_SHA256=$SWEEP_PREVIOUS_SHA"
    echo "PRIVACY_REQUESTED=$PRIVACY_REQUESTED"
    echo "PRIVACY_SHA256=${PRIVACY_SHA256:-absent}"
    echo "PRIVACY_STATE=$PRIVACY_STATE"
    echo "PRIVACY_PATH=$PRIVACY_META_PATH"
    echo "SWEEP_TIMER_STATE=$SWEEP_TIMER_STATE"
    echo "SWEEP_SERVICE_STATE=$SWEEP_SERVICE_STATE"
    echo "SWEEP_ENV_STATE=$SWEEP_ENV_STATE"
    echo "LEGACY_PREV_PRESENT=$LEGACY_PREV_PRESENT"
    echo "STARTED_AT=$STARTED_AT"
    echo "FINISHED_AT=$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  } >"$META"
}

write_meta "pending" "none"

echo "preflight_ok release_id=$RELEASE_ID api_sha256=$API_SHA256 sweep_sha256=$SWEEP_SHA256" \
  "api_existed=$API_EXISTED sweep_existed=$SWEEP_EXISTED legacy_prev_present=$LEGACY_PREV_PRESENT" \
  "privacy_requested=$PRIVACY_REQUESTED sweep_timer=$SWEEP_TIMER_STATE" \
  "sweep_service=$SWEEP_SERVICE_STATE sweep_env=$SWEEP_ENV_STATE"
case "$SWEEP_ENV_STATE" in
  disabled | unset_default_false) ;;
  *)
    echo "sweep_preflight_warning env=$SWEEP_ENV_STATE" \
      "action=operator_must_confirm_DELETION_SWEEP_ENABLED_false_out_of_band"
    ;;
esac

wait_ready() {
  attempt=1
  while [ "$attempt" -le "$READY_ATTEMPTS" ]; do
    if curl -fsS "$READY_URL" >/dev/null 2>&1; then
      return 0
    fi
    attempt=$((attempt + 1))
    if [ "$attempt" -le "$READY_ATTEMPTS" ]; then
      sleep "$READY_RETRY_DELAY"
    fi
  done
  return 1
}

rollback() {
  reason="$1"
  rb_failed=0

  echo "rollback_start reason=$reason privacy_rollback=not_applicable"
  if [ "$PRIVACY_REQUESTED" -eq 1 ]; then
    # Privacy is staged only after the pair is committed, so a rollback has
    # nothing to restore. Record that explicitly instead of leaving a stale
    # "pending" claim in release.env.
    PRIVACY_STATE="skipped_rollback"
    PRIVACY_META_PATH="absent"
  fi

  if [ "$API_EXISTED" -eq 1 ]; then
    if ! $SUDO mv -f "$BACKUP_DIR/pam-api" "$APP_DIR/pam-api"; then
      echo "rollback_failed step=restore_api" >&2
      rb_failed=1
    fi
  elif [ -f "$APP_DIR/pam-api" ]; then
    if ! $SUDO mv -f "$APP_DIR/pam-api" "$QUARANTINE_API"; then
      echo "rollback_failed step=quarantine_api" >&2
      rb_failed=1
    fi
  fi

  if [ "$SWEEP_EXISTED" -eq 1 ]; then
    if ! $SUDO mv -f "$BACKUP_DIR/pam-sweep" "$APP_DIR/pam-sweep"; then
      echo "rollback_failed step=restore_sweep" >&2
      rb_failed=1
    fi
  elif [ -f "$APP_DIR/pam-sweep" ]; then
    if ! $SUDO mv -f "$APP_DIR/pam-sweep" "$QUARANTINE_SWEEP"; then
      echo "rollback_failed step=quarantine_sweep" >&2
      rb_failed=1
    fi
  fi

  if [ "$rb_failed" -eq 0 ]; then
    if ! $SUDO systemctl restart "$SERVICE"; then
      echo "rollback_failed step=restart" >&2
      rb_failed=1
    fi
  fi

  if [ "$rb_failed" -eq 0 ] && ! wait_ready; then
    echo "rollback_failed step=readiness" >&2
    rb_failed=1
  fi

  if [ "$rb_failed" -eq 0 ]; then
    if [ "$API_EXISTED" -eq 1 ]; then
      restored_api="$(sha_of "$APP_DIR/pam-api")"
      if [ "$restored_api" != "$API_PREVIOUS_SHA" ]; then
        echo "rollback_failed step=verify_api expected=$API_PREVIOUS_SHA actual=$restored_api" >&2
        rb_failed=1
      fi
    elif [ -f "$APP_DIR/pam-api" ]; then
      echo "rollback_failed step=verify_api expected=absent actual=present" >&2
      rb_failed=1
    fi
  fi

  if [ "$rb_failed" -eq 0 ]; then
    if [ "$SWEEP_EXISTED" -eq 1 ]; then
      restored_sweep="$(sha_of "$APP_DIR/pam-sweep")"
      if [ "$restored_sweep" != "$SWEEP_PREVIOUS_SHA" ]; then
        echo "rollback_failed step=verify_sweep expected=$SWEEP_PREVIOUS_SHA actual=$restored_sweep" >&2
        rb_failed=1
      fi
    elif [ -f "$APP_DIR/pam-sweep" ]; then
      echo "rollback_failed step=verify_sweep expected=absent actual=present" >&2
      rb_failed=1
    fi
  fi

  write_meta "$([ "$rb_failed" -eq 0 ] && echo rolled_back || echo rollback_failed)" "$reason"

  if [ "$rb_failed" -eq 0 ]; then
    echo "rollback_ok reason=$reason api_sha256=$API_PREVIOUS_SHA" \
      "sweep_sha256=$SWEEP_PREVIOUS_SHA readiness=ok"
    return 0
  fi
  echo "rollback_failed reason=$reason" >&2
  return 1
}

# --- Swap both binaries, restart once, then verify the pair. -----------------

fail_reason=""
# $SUDO is intentionally unquoted so the default "sudo -n" can word-split.
if ! $SUDO mv -f "$STAGED_DIR/pam-api" "$APP_DIR/pam-api"; then
  fail_reason="api_install_failed"
elif ! $SUDO mv -f "$STAGED_DIR/pam-sweep" "$APP_DIR/pam-sweep"; then
  fail_reason="sweep_install_failed"
elif ! $SUDO systemctl restart "$SERVICE"; then
  fail_reason="restart_failed"
fi

if [ -z "$fail_reason" ] && ! wait_ready; then
  fail_reason="readiness_failed"
fi

if [ -z "$fail_reason" ]; then
  installed_api="$(sha_of "$APP_DIR/pam-api")"
  if [ "$installed_api" != "$API_SHA256" ]; then
    fail_reason="post_install_api_checksum_mismatch"
  fi
fi

if [ -z "$fail_reason" ]; then
  installed_sweep="$(sha_of "$APP_DIR/pam-sweep")"
  if [ "$installed_sweep" != "$SWEEP_SHA256" ]; then
    fail_reason="post_install_sweep_checksum_mismatch"
  fi
fi

if [ -n "$fail_reason" ]; then
  echo "deploy_failed reason=$fail_reason" >&2
  if rollback "$fail_reason"; then
    exit 3
  fi
  exit 4
fi

# Committed: the verified pair stays active and this run's backups are removed
# so a later deploy can never mistake them for a fresh backup.
rm -f "$BACKUP_DIR/pam-api" "$BACKUP_DIR/pam-sweep" "$STAGED_API" "$STAGED_SWEEP"
rmdir "$BACKUP_DIR" 2>/dev/null || true

# Privacy is copied only now, after both services binaries are committed. A
# failed or rolled-back deploy therefore leaves no operator binary behind.
stage_privacy() {
  [ "$PRIVACY_REQUESTED" -eq 1 ] || return 0
  PRIVACY_STATE="failed"
  PRIVACY_META_PATH="absent"
  if ! mkdir -p "$PRIVACY_DIR"; then
    echo "privacy_stage_failed step=mkdir path=$PRIVACY_DIR" >&2
    rm -f "$STAGED_PRIVACY" 2>/dev/null || true
    return 1
  fi
  if ! cp "$STAGED_PRIVACY" "$PRIVACY_PATH"; then
    echo "privacy_stage_failed step=copy path=$PRIVACY_PATH" >&2
    rm -f "$PRIVACY_PATH" "$STAGED_PRIVACY" 2>/dev/null || true
    return 1
  fi
  if ! chmod 0755 "$PRIVACY_PATH"; then
    echo "privacy_stage_failed step=chmod path=$PRIVACY_PATH" >&2
    rm -f "$PRIVACY_PATH" "$STAGED_PRIVACY" 2>/dev/null || true
    return 1
  fi
  staged_privacy="$(sha_of "$PRIVACY_PATH")"
  if [ "$staged_privacy" != "$PRIVACY_SHA256" ]; then
    echo "privacy_stage_failed step=checksum expected=$PRIVACY_SHA256" \
      "actual=$staged_privacy" >&2
    rm -f "$PRIVACY_PATH" "$STAGED_PRIVACY" 2>/dev/null || true
    return 1
  fi
  if ! printf '%s  pam-privacy\n' "$PRIVACY_SHA256" >"$PRIVACY_DIR/pam-privacy.sha256" ||
    ! chmod 0644 "$PRIVACY_DIR/pam-privacy.sha256"; then
    echo "privacy_stage_failed step=checksum_file path=$PRIVACY_DIR" >&2
    rm -f "$PRIVACY_PATH" "$PRIVACY_DIR/pam-privacy.sha256" "$STAGED_PRIVACY" 2>/dev/null || true
    return 1
  fi
  PRIVACY_STATE="staged"
  PRIVACY_META_PATH="$PRIVACY_PATH"
  rm -f "$STAGED_PRIVACY" 2>/dev/null || true
  return 0
}

privacy_rc=0
if ! stage_privacy; then
  privacy_rc=1
fi
write_meta "committed" "none"

if [ "$privacy_rc" -ne 0 ]; then
  echo "release_pair_committed privacy_stage_failed=1 pair_rolled_back=0" >&2
  exit 5
fi

echo "release_pair_ok release_id=$RELEASE_ID api_sha256=$API_SHA256" \
  "sweep_sha256=$SWEEP_SHA256 privacy_sha256=${PRIVACY_SHA256:-absent}" \
  "privacy_state=$PRIVACY_STATE privacy_path=$PRIVACY_META_PATH" \
  "legacy_prev_present=$LEGACY_PREV_PRESENT readiness=ok"
