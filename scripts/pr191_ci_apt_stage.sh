#!/bin/sh
# Sourced only by the guarded disposable hosted N2 runner.
# No package source, key, authentication or product trust changes.
ci_apt_config() {
  # APT_CONFIG is read before the standard configuration, so also pass
  # explicit options to the CI-only package preparation commands below.
  cat > "$1" <<'APT'
Acquire::http::Timeout "30";
Acquire::https::Timeout "30";
Acquire::Retries "2";
DPkg::Lock::Timeout "60";
APT
}
ci_apt_stage() {
  (
    stage="$1"
    budget="$2"
    shift 2
    started="$(date +%s)"
    echo "N2_APT_STAGE_BEGIN=$stage budget_s=$budget"
    if sudo timeout --kill-after=15s "${budget}s" env DEBIAN_FRONTEND=noninteractive apt-get \
      -o APT::Update::Error-Mode=any -o Acquire::Retries=2 \
      -o Acquire::http::Timeout=30 -o Acquire::https::Timeout=30 \
      -o DPkg::Lock::Timeout=60 "$@"; then
      echo "N2_APT_STAGE_END=$stage elapsed_s=$(($(date +%s)-started))"
    else
      rc=$?
      echo "N2_APT_STAGE_FAILED=$stage rc=$rc elapsed_s=$(($(date +%s)-started))" >&2
      exit "$rc"
    fi
  )
}
