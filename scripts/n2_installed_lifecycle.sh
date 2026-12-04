#!/bin/sh
# Exact-head clean-VM N2 installer lifecycle. Never run on a shared Host.
set -eu
# Owner-approved retirement of the two unsupported Legacy N2 lanes.
# Retain historical fixture bodies for the P4 caller/source inventory.
test "${PR178_SCOPED_N2:-0}" = 1
test "${PR188_OFFLINE_RETIREMENT:-0}" = 0
test "${GITHUB_ACTIONS:-}" = true
test "${RUNNER_ENVIRONMENT:-}" = github-hosted
case "${GITHUB_JOB:-}" in
  prepared-n2|prepared-s25) test -n "${BW_BUILD_CLAIM:?}"; python3 scripts/release_native_input.py --prepared-tag >/dev/null ;;
esac
test "$(id -u)" != 0
sudo -n true
grep -q '^ID=ubuntu$' /etc/os-release
grep -Eq '^VERSION_ID="?24\.04"?$' /etc/os-release
test ! -e /var/lib/incus
test ! -e /var/lib/boxweave
test ! -e /var/lib/boxweave-native-prereq-v1.json
test ! -e /usr/local/bin/boxweave
test ! -e /etc/systemd/system/boxweave.service
test ! -e /etc/systemd/system/boxweave-ipv4-retirement.service
! id boxweave >/dev/null 2>&1
# Disposable hosted VM only: the root observer requires a protected parent chain.
sudo python3 - <<'PYCI'
import os, stat
for path in ("/", "/usr", "/usr/local", "/usr/local/bin"):
    st = os.lstat(path)
    assert stat.S_ISDIR(st.st_mode) and st.st_uid == 0, path
    if path in ("/usr/local", "/usr/local/bin"):
        os.chmod(path, stat.S_IMODE(st.st_mode) & ~0o022)
    assert not os.lstat(path).st_mode & 0o022, path
    print("N2_ROOT_PARENT_PROTECTED", path, oct(stat.S_IMODE(os.lstat(path).st_mode)), flush=True)
PYCI
work="$(mktemp -d -p /tmp bw-n2-installed.XXXXXX)"
chmod 0755 "$work"
commit="$(git rev-parse HEAD)"
test "$commit" = "${N2_EXACT_HEAD:?}"
echo "N2_INSTALL_SOURCE=$commit"
echo "N2_EVIDENCE_LANE=${N2_EVIDENCE_LANE:?}"
# Observe the pre-existing runner environment before native bootstrap.
# This is read-only diagnostic evidence, never a WAN positive control.
if test "${P1B_S2_NATIVE:-0}" = 1; then
  sudo env GITHUB_ACTIONS=true RUNNER_ENVIRONMENT=github-hosted python3 scripts/pr191_wan_host_observe.py prebootstrap
fi
release_version=""
if test -n "${BW_BUILD_CLAIM:-}"; then
  prepared_tag="$(python3 scripts/release_native_input.py --prepared-tag)"
  release_version="${prepared_tag#v}"
fi
case "${GITHUB_REF:-}" in
  refs/heads/release/*) release_version="$(python3 scripts/pr191_s2_ci_gate.py --release-version)" ;;
esac
# A controlled release must use the original packaged candidate. Only the
# separate negative/upgrade witness and ordinary PR regression may build.
if test -n "$release_version"; then
  python3 scripts/release_native_input.py --directory "${BW_RELEASE_ASSETS:?}" --seal "${BW_RELEASE_SEAL:?}"     --tag "v$release_version" --source "$commit" --destination "$work/candidate-a"
else
  CGO_ENABLED=1 go build -trimpath -buildvcs=false -ldflags "-X main.version=1.0.0-dev.n2-a -X main.commit=$commit -buildid=" -o "$work/candidate-a" ./cmd/boxweave
fi
CGO_ENABLED=1 go build -trimpath -buildvcs=false -ldflags "-X main.version=1.0.0-dev.n2-b -X main.commit=$commit -buildid=" -o "$work/candidate-b" ./cmd/boxweave
first="$(sha256sum "$work/candidate-a" | cut -d' ' -f1)"
next="$(sha256sum "$work/candidate-b" | cut -d' ' -f1)"
test "$first" != "$next"
echo "N2_INSTALL_CANDIDATE_SHA256=$first"
# CI package selection: unrelated optional repository is not needed.
# Required repository signatures and exact package checks are unchanged.
sudo env GITHUB_ACTIONS="$GITHUB_ACTIONS" RUNNER_ENVIRONMENT="$RUNNER_ENVIRONMENT" python3 scripts/pr191_ci_apt_sources.py
# Keep network retries and wall-clock limits independent of the job timeout.
# On a disposable VM, a timeout fails the lane; never retry an interrupted dpkg
# or native bootstrap automatically. Preserve the package manager's output.
. scripts/pr191_ci_apt_stage.sh
ci_apt_stage ubuntu-index 180 update
ci_apt_stage ubuntu-packages 300 install -y --no-install-recommends ca-certificates curl gpg dnsmasq-base conntrack nftables iproute2
# N3 guard prerequisite, not final installed Peer acceptance.
if test "${PR178_SCOPED_N2:-0}" = 1; then
  CGO_ENABLED=1 go test -c -o "$work/n3-direction.test" ./internal/install
  for attempt in 1 2 3; do
    sudo unshare --net -- env BOXWEAVE_PR178_DIRECTION_NETNS=isolated-v1 "$work/n3-direction.test" -test.run '^TestPR178N3NativeDirectionGuard$' -test.v
  done
  echo PR178_N3_GUARD_PREREQUISITE=PASS
fi
echo "N2_STAGE_BEGIN=incus-signing-key"
curl -fsSL --connect-timeout 15 --max-time 35 https://pkgs.zabbly.com/key.asc -o "$work/key.asc"
python3 scripts/pr191_ci_apt_sources.py verify-incus-key "$work/key.asc"
echo "N2_STAGE_END=incus-signing-key"
sudo install -m 0644 "$work/key.asc" /etc/apt/keyrings/bw-n2-install.asc
echo 'deb [arch=amd64 signed-by=/etc/apt/keyrings/bw-n2-install.asc] https://pkgs.zabbly.com/incus/stable noble main' | sudo tee /etc/apt/sources.list.d/bw-n2-install.list >/dev/null
ci_apt_stage incus-index 180 update
pkg="$(python3 scripts/pr191_ci_apt_sources.py incus-package)"
test -n "$pkg"
ci_apt_config "$work/ci-apt.conf"
echo "N2_STAGE_BEGIN=native-plan"
sudo timeout --kill-after=15s 120s env DEBIAN_FRONTEND=noninteractive APT_CONFIG="$work/ci-apt.conf" "$work/candidate-a" native-plan -incus-package-version "$pkg" > "$work/bootstrap-plan.json"
echo "N2_STAGE_END=native-plan"
digest="$(python3 -c 'import json,sys;x=json.load(open(sys.argv[1]));assert x["mode"]=="fresh-install-proposed";print(x["plan_sha256"])' "$work/bootstrap-plan.json")"
# The actual product installer must still perform the reviewed package plan.
# Use runner-only APT configuration, not a modification to the product.
echo "N2_STAGE_BEGIN=native-bootstrap"
sudo timeout --kill-after=15s 600s env DEBIAN_FRONTEND=noninteractive APT_CONFIG="$work/ci-apt.conf" "$work/candidate-a" native-bootstrap -incus-package-version "$pkg" -native-plan-sha256 "$digest" -approve-native-bootstrap > "$work/bootstrap-apply.json" || {
  rc=$?
  echo "N2_STAGE_FAILED=native-bootstrap rc=$rc" >&2
  exit "$rc"
}
echo "N2_STAGE_END=native-bootstrap"
python3 - "$work/bootstrap-apply.json" <<'PY'
import ipaddress,json,sys
x=json.load(open(sys.argv[1]))
assert x["mode"]=="new-daemon-ready",x
p=ipaddress.ip_interface(x["ipv4_bridge_prefix"])
assert p.network.prefixlen<=21 and x["ipv4_address_pool"]>=2045,x
print("N2_CLEAN_BOOTSTRAP_ADDRESS_POOL=PASS",p,x["ipv4_address_pool"],flush=True)
PY
uid="$(id -u boxweave)"
project="user-$uid"
bridge="incusbr-$uid"
test "$(sudo incus project get "$project" restricted)" = true
test -z "$(sudo incus list --all-projects -c n -f csv)"
if test "${P1B_S2_NOQUOTA:-0}" = 1; then
  test "${P1B_S2_PHYSICAL_QUOTA:-0}" = 0
  test "${P1B_S2_ALTPOOL:-0}" = 0
  . scripts/pr191_scoped_noquota_lab.sh
fi
if test "${P1B_S2_PHYSICAL_QUOTA:-0}" = 1 || test "${P1B_S2_ALTPOOL:-0}" = 1; then
  test "${PR178_SCOPED_N2:-0}" = 1
  test "${P1B_S2_NOQUOTA:-0}" = 0
  if test "${P1B_S2_ALTPOOL:-0}" = 1; then
    test "${P1B_S2_PHYSICAL_QUOTA:-0}" = 0
  fi
  # Select the original independent quota fixture before the fresh review,
  # never alter an installed or populated Scoped Project.
  . scripts/s2_ext4_quota_pool_lab.sh
  sudo incus profile device set default root pool=bw-s2-native-pool --project "$project"
  test "$(sudo incus profile device get default root pool --project "$project")" = bw-s2-native-pool
  if test "${P1B_S2_ALTPOOL:-0}" = 1; then
    test "${P1B_S2_PHYSICAL_QUOTA:-0}" = 0
    . scripts/s2_p2_alternate_pool_setup.sh
  fi
fi
if test "${PR178_SCOPED_N2:-0}" = 1; then
  if test "${PR182_SCOPED_RETIREMENT:-0}" = 1; then
    # Retired positive Legacy plan becomes explicit refusal/no-effect proof.
    sudo incus project show "$project" > "$work/legacy-project-before"
    sudo incus profile show default --project "$project" > "$work/legacy-profile-before"
    if sudo sh install.sh --plan --guided-fresh-plan --local-binary "$work/candidate-a" --sha256 "$first" > "$work/legacy-refusal.log" 2>&1; then
      echo "retired Legacy plan unexpectedly accepted" >&2
      exit 1
    fi
    grep -Fq 'scoped fresh only: legacy installation and upgrade unsupported' "$work/legacy-refusal.log"
    test ! -e /var/lib/boxweave
    test ! -e /var/lib/boxweave-native-prereq-v1.json
    test ! -e /var/lib/boxweave-scoped-peer-v2
    test ! -e /usr/local/bin/boxweave
    sudo incus project show "$project" > "$work/legacy-project-after"
    sudo incus profile show default --project "$project" > "$work/legacy-profile-after"
    cmp "$work/legacy-project-before" "$work/legacy-project-after"
    cmp "$work/legacy-profile-before" "$work/legacy-profile-after"
    test -z "$(sudo incus list --all-projects -c n -f csv)"
    echo P1B_SCOPED_LEGACY_FRESH_PLAN_REFUSED_NO_EFFECT=PASS
  fi
  sudo sh install.sh --plan --scoped-peer-fresh --local-binary "$work/candidate-a" --sha256 "$first" > "$work/scoped-plan.txt"
  grep -Eq '^scoped_fresh_review_sha256=[a-f0-9]{64}$' "$work/scoped-plan.txt"
  grep -Fxq "project=$project" "$work/scoped-plan.txt"
  test ! -e /var/lib/boxweave-scoped-peer-v2
  test ! -e /usr/local/bin/boxweave
  echo INSTALL_SCOPED_READONLY_PLAN=PASS
  host_review="$(sed -n 's/^host_machine_id_sha256=//p' "$work/scoped-plan.txt")"
  test -n "$host_review"
  stale_review="$(printf '%064d' 0)"
  if sudo sh install.sh --apply --scoped-peer-fresh --project "$project" --local-binary "$work/candidate-a" --sha256 "$first" --confirm-host-sha256 "$host_review" --scoped-fresh-review-sha256 "$stale_review" > "$work/scoped-stale.log" 2>&1; then
    echo "stale scoped plan unexpectedly accepted" >&2
    exit 1
  fi
  grep -Fq "scoped fresh review digest changed" "$work/scoped-stale.log"
  test ! -e /var/lib/boxweave-scoped-peer-v2
  test ! -e /usr/local/bin/boxweave
  echo INSTALL_SCOPED_STALE_PLAN_REFUSED=PASS
  python3 scripts/n2_installed_lifecycle.py tty-install-scoped "$project" "$work/candidate-a" "$first"
  installed=/usr/local/bin/boxweave
  sudo systemctl is-active --quiet boxweave.service boxweave-scoped-guard.service boxweave-scoped-lifecycle.service
  sudo "$installed" install-status -project "$project" > "$work/scoped-active.json"
  python3 - "$work/scoped-active.json" <<'CHECK'
import json,sys
x=json.load(open(sys.argv[1]))
assert x["scoped_peer_mode"]=="SCOPED_PEER_FRESH_V2" and x["service_active"] and not x["restart_required"],x
CHECK
  echo PR178_N2_INSTALL=PASS
  if sudo "$installed" upgrade -project "$project" -source-binary "$work/candidate-b" -expect-sha256 "$next" -approve-local; then
    echo "scoped upgrade unexpectedly accepted" >&2
    exit 1
  fi
  test ! -e /var/lib/boxweave-installer-backup
  if sudo sh uninstall.sh --plan --scope full --project "$project" > "$work/scoped-uninstall.log" 2>&1; then
    echo "scoped uninstall unexpectedly accepted" >&2
    exit 1
  fi
  grep -Fq "scoped v2 retirement requires" "$work/scoped-uninstall.log"
  if sudo sh install.sh --plan --upgrade --local-binary "$work/candidate-b" --sha256 "$next" > "$work/scoped-upgrade.log" 2>&1; then
    echo "scoped wrapper upgrade unexpectedly accepted" >&2
    exit 1
  fi
  grep -Fq "scoped installation evidence exists" "$work/scoped-upgrade.log"
  sudo systemctl is-active --quiet boxweave.service boxweave-scoped-guard.service boxweave-scoped-lifecycle.service
  test ! -e /var/lib/boxweave-installer-backup
  echo INSTALL_SCOPED_WRAPPERS_REFUSE_LEGACY=PASS
  echo PR178_N2_FRESH_ONLY=PASS
else
  sudo incus project show "$project" > "$work/guided-project-before"
  sudo incus profile show default --project "$project" > "$work/guided-profile-before"
  sudo sh install.sh --plan --guided-fresh-plan --local-binary "$work/candidate-a" --sha256 "$first" > "$work/guided-plan.txt"
  grep -Fq 'GUIDED_FRESH_PLAN_ONLY:' "$work/guided-plan.txt"
  grep -Fq 'Reviewed native preparation:' "$work/guided-plan.txt"
  test ! -e /var/lib/boxweave
  test ! -e /var/lib/boxweave-native-prereq-v1.json
  test ! -e /usr/local/bin/boxweave
  sudo incus project show "$project" > "$work/guided-project-after"
  sudo incus profile show default --project "$project" > "$work/guided-profile-after"
  cmp "$work/guided-project-before" "$work/guided-project-after"
  cmp "$work/guided-profile-before" "$work/guided-profile-after"
  echo I2_GUIDED_LEGACY_PREVIEW_NO_EFFECT=PASS
  python3 scripts/n2_installed_lifecycle.py tty-install "$project" "$work/candidate-a" "$first"
fi
installed=/usr/local/bin/boxweave
installed_sha="$(sudo sha256sum "$installed" | cut -d' ' -f1)"
test "$installed_sha" = "$first"
echo "N2_INSTALLED_CANDIDATE_SHA256=$installed_sha"
if test "${PR178_SCOPED_N2:-0}" != 1; then
sudo systemctl is-active --quiet boxweave.service
sudo systemctl is-active --quiet boxweave-ipv4-retirement.service
test "$(sudo sha256sum "$installed" | cut -d' ' -f1)" = "$first"
sudo "$installed" install-status -project "$project" > "$work/active.json"
python3 - "$work/active.json" <<'PY'
import json,sys
x=json.load(open(sys.argv[1]))
assert x["service_active"] and not x["restart_required"] and len(x["retirement_unit_sha256"])==64
print("N2_INSTALLED_HELPER_ACTIVATION=PASS",flush=True)
PY
fi
# H3A: real installed CLI with a private disposable DB, no live auth change.
h3a_pid="$(sudo systemctl show boxweave.service -p MainPID --value)"
sudo runuser -u boxweave -- "$installed" oauth-status -project "$project" > "$work/h3a-before.json"
sudo python3 scripts/pr188_h3a_oauth.py --binary "$installed" --project "$project"
sudo runuser -u boxweave -- "$installed" oauth-status -project "$project" > "$work/h3a-after.json"
cmp "$work/h3a-before.json" "$work/h3a-after.json"
test "$(sudo systemctl show boxweave.service -p MainPID --value)" = "$h3a_pid"
echo PR188_H3A_INSTALLED_NO_EFFECT=PASS
sudo incus image copy images:ubuntu/24.04 local: --target-project "$project" --alias boxweave-ubuntu-24.04 >/dev/null
# D1 exact-head installed read-only observations before workload admission.
d1_pid="$(sudo systemctl show boxweave.service -p MainPID --value)"
for actor in root boxweave; do
  if test "$actor" = root; then
    sudo "$installed" doctor -project "$project" > "$work/d1-$actor.json"
  else
    sudo runuser -u boxweave -- "$installed" doctor -project "$project" > "$work/d1-$actor.json"
  fi
done
python3 - "$work/d1-root.json" "$work/d1-boxweave.json" "${PR178_SCOPED_N2:-0}" <<'D1CHECK'
import json,sys
root,svc=(json.load(open(p)) for p in sys.argv[1:3])
for x in (root,svc):
    d=x["diagnostic"]
    assert x["ready"] and x["native"]["ready"] and x["schema_version"]==8
    assert d["version"]==1 and d["database"]["state"]=="OBSERVED" and d["database"]["epoch_ns"]>0
    assert d["coverage"]=="PARTIAL_D2_DIAGNOSIS" and not d["cross_source_atomic"] and d["mcp"]["reason"]=="LOCAL_HTTP_401_ONLY_AUTHENTICATED_MCP_NOT_CHECKED"
    assert d["installation"]["installed_identity"]=="VERIFIED" and d["installation"]["runtime"]=="VERIFIED"
r,s=(x["diagnostic"]["installation"] for x in (root,svc))
if sys.argv[3]=="1":
    assert r["mode"]=="SCOPED_V2" and r["root_proof"]=="VERIFIED",r
    assert root["diagnostic"]["scoped_ledger"]=={"owned":0,"retired":0}
    assert s["candidate"]=="SCOPED_V2" and s["mode"]=="UNVERIFIED" and s["root_proof"]=="ROOT_AUTHORITY_REQUIRED",s
else:
    assert r["mode"]=="LEGACY" and s["mode"]=="LEGACY",(r,s)
for x in (root,svc):
    d=x["diagnostic"]
    assert d["ledger"]["active_count"]==0 and d["ledger"]["forward_confirmed"]==0,d
    assert d["native_inventory"]["state"]=="OBSERVED" and d["native_inventory_info"]["entire_project_inventory_scanned"],d
    assert d["forward_devices"]["state"]=="OBSERVED" and d["forward_verified"]==0,d
    assert d["oauth"]["state"]=="OBSERVED" and d["tunnel"]["state"]=="NOT_CHECKED" and d["packet_reachability"]["state"]=="NOT_CHECKED",d
    assert d["forward_policy"]["state"]=="OBSERVED",d
if sys.argv[3]=="1":
    assert root["diagnostic"]["root_policy"]["state"]=="OBSERVED" and root["diagnostic"]["root_policy"]["kernel_guard"]=="OBSERVED",root["diagnostic"]["root_policy"]
    assert root["diagnostic"]["ledger"]["peer_capacity"]["retained_directions"]==0
    assert "address_retirement" not in root and "address_retirement" not in svc
    assert svc["diagnostic"]["root_policy"]["state"]=="ROOT_AUTHORITY_REQUIRED"
else:
    assert root["diagnostic"]["root_policy"]["state"]=="NOT_APPLICABLE"
    assert root["address_retirement"]["pending"]==0
print("PR177_D2_INSTALLED_EMPTY_DIAGNOSTIC_COVERAGE=PASS",flush=True)
print("PR177_D1_INSTALLED_MODE_AND_AUTHORITY=PASS",flush=True)
D1CHECK
test "$d1_pid" = "$(sudo systemctl show boxweave.service -p MainPID --value)"
echo PR177_D1_INSTALLED_NO_SERVICE_RESTART=PASS
if test "${P1B_S2_NOQUOTA:-0}" = 1; then
  test "$(sudo incus profile device get default root pool --project "$project")" = bw-s2-noquota-pool
  test "$(sudo incus storage get bw-s2-noquota-pool source)" = "$work/noquota-mounted/native-pool"
  test "$(findmnt -n -o SOURCE --mountpoint "$work/noquota-mounted")" = "$noquota_loop"
  test "$(stat -Lc '%d' "$work/noquota-mounted/native-pool")" != "$(stat -Lc '%d' /)"
  python3 - "$work/d1-root.json" "$work/d1-boxweave.json" "$first" "$commit" <<'NOQUOTA'
import json,sys
for path in sys.argv[1:3]:
    d=json.load(open(path))
    n=d["native"]
    assert d["ready"] is True and n["ready"] is True
    assert d["commit"]==sys.argv[4]
    assert n["selected_storage_pool_ready"] is True and n["selected_storage_quota_verified"] is False
    assert any("STORAGE_QUOTA_UNVERIFIED" in w for w in n["warnings"])
print("P1B_SCOPED_NOQUOTA_INSTALLED_ROOT_AND_RESTRICTED_WARNING=PASS")
NOQUOTA
  test "$(sudo sha256sum "$installed" | cut -d' ' -f1)" = "$first"
  test -z "$(sudo incus list --all-projects -c n -f csv)"
fi
d3_absent="d1-$(printf '%064d' 0)"
d3_rc=0
sudo "$installed" recover --plan --issue "$d3_absent" -project "$project" > "$work/d3-absent.json" || d3_rc=$?
test "$d3_rc" = 1
python3 - "$work/d3-absent.json" <<'D3ABSENT'
import json,sys
p=json.load(open(sys.argv[1]))
assert p["status"]=="BLOCKED_UNPROVEN" and p["reason"]=="ISSUE_NOT_PRESENT_OR_OUTSIDE_COVERAGE"
assert not p["can_repair"] and not p["apply_available"] and "review_sha256" not in p and not p["native_retried"],p
print("PR177_D3_INSTALLED_ABSENT_ISSUE_NO_EFFECT=PASS",flush=True)
D3ABSENT
test "$d1_pid" = "$(sudo systemctl show boxweave.service -p MainPID --value)"
# H1A uses the installed exact-head observer, without requiring controller runtime.
sudo python3 scripts/pr188_h1a_observe.py "$project" active-empty
sudo python3 scripts/pr188_h1b_plan.py "$project" active-empty
sudo systemctl stop boxweave.service
sudo python3 scripts/pr188_h1a_observe.py "$project" offline-empty
sudo python3 scripts/pr188_h1b_plan.py "$project" offline-empty --negative-fixtures
sudo systemctl start boxweave.service
sudo systemctl is-active --quiet boxweave.service


(umask 077; sudo runuser -u boxweave -- "$installed" token-create -project "$project" -ttl 30m > "$work/actor.receipt")
sudo python3 scripts/pr188_h3b_installed.py "$project" "$work/actor.receipt" "${PR178_SCOPED_N2:-0}"
sudo python3 scripts/pr188_h4a_installed.py "$project" "$work/actor.receipt" "${PR178_SCOPED_N2:-0}"
case "${PR211_SUITE:-}" in
  local|mcp|automatic)
    test -z "$release_version"
    test "$(sudo sha256sum "$installed" | cut -d' ' -f1)" = "$first"
    if test "$PR211_SUITE" = automatic; then
      sudo env GITHUB_ACTIONS="$GITHUB_ACTIONS" RUNNER_ENVIRONMENT="$RUNNER_ENVIRONMENT" python3 scripts/pr211_project_repair_discard.py "$project" "$PR211_SUITE"
      # Advisory suite runs only after the existing automatic lane passes.
      # Publish the private receipt path, never the credential or its content.
      if test "${GITHUB_EVENT_NAME:-}" = pull_request && test -n "${RUNNER_TEMP:-}"; then
        printf '%s\n' "$work/actor.receipt" > "$RUNNER_TEMP/mcp-suite-receipt.path" || echo "MCP portable advisory receipt path unavailable" >&2
      fi
    else
      # Separate, deliberately non-release candidate. The installed normal
      # candidate-a is used for the entire baseline; the fixture is activated
      # through an ordinary reviewed forward upgrade only for fault scenarios.
      overlay="$(python3 scripts/pr211_fault_fixture.py "$PWD" "$work/pr211-fault-overlay")"
      CGO_ENABLED=1 go build -overlay "$overlay" -trimpath -buildvcs=false -ldflags "-X main.version=1.0.0-dev.n2-fault -X main.commit=$commit -buildid=" -o "$work/pr211-fault-candidate" ./cmd/boxweave
      fixture_sha="$(sha256sum "$work/pr211-fault-candidate" | cut -d' ' -f1)"
      test "$fixture_sha" != "$first"
      for marker in PR211_FIXTURE_VERIFIED_PROJECT_REPLY_UNAVAILABLE PR211_FIXTURE_VERIFIED_DISCARD_SETTLEMENT_UNAVAILABLE; do
        if grep -aFq "$marker" "$work/candidate-a"; then
          echo "ordinary candidate contains fault fixture" >&2
          exit 1
        fi
        grep -aFq "$marker" "$work/pr211-fault-candidate"
      done
      echo PR211_FAULT_BUILD_ISOLATION=PASS
      sudo env GITHUB_ACTIONS="$GITHUB_ACTIONS" RUNNER_ENVIRONMENT="$RUNNER_ENVIRONMENT" python3 scripts/pr211_project_repair_discard.py "$project" "$PR211_SUITE" "$work/pr211-fault-candidate" "$fixture_sha"
    fi
    exit 0
    ;;
  "") ;;
  *) echo "unsupported PR211 suite" >&2; exit 1 ;;
esac
if test "${P1B_S2_NOQUOTA:-0}" = 1; then
  test -z "$(sudo incus list --all-projects -c n -f csv)"
  test "$(sudo incus profile device get default root pool --project "$project")" = bw-s2-noquota-pool
  sudo systemctl is-active --quiet boxweave.service boxweave-scoped-guard.service boxweave-scoped-lifecycle.service
  echo P1B_SCOPED_NOQUOTA_INSTALLED_LIFECYCLE_NATIVE_ABSENCE=PASS
  exit 0
fi
if test "${P1B_S2_ALTPOOL:-0}" = 1; then
  CGO_ENABLED=1 go build -trimpath -o "$work/s2-altpool-probe" ./scripts/s2_p2_alternate_pool_probe.go
  sudo env GITHUB_ACTIONS="$GITHUB_ACTIONS" RUNNER_ENVIRONMENT="$RUNNER_ENVIRONMENT" N2_EXACT_HEAD="$N2_EXACT_HEAD" python3 scripts/pr191_scoped_altpool.py "$project" "$work/actor.receipt" "$first"
  exit 0
fi
if test "${P1B_S2_AUTH_RACES:-0}" = 1; then
  test "${PR178_SCOPED_N2:-0}" = 1
  CGO_ENABLED=1 go build -trimpath -o "$work/s2-p1-list-debugger-probe" ./scripts/s2_p1_operation_list_boundary_probe.go
  CGO_ENABLED=1 go build -trimpath -o "$work/s2-private-read-probe" ./scripts/s2_p1_private_read_inflight_probe.go
  CGO_ENABLED=1 go build -trimpath -o "$work/s2-private-read-proxy" ./scripts/s2_p1_private_read_delay_proxy.go
  sh scripts/pr191_scoped_auth_races.sh "$project" "$work/actor.receipt" "$first"
  exit 0
fi
if test "${P1B_S2_PHYSICAL_QUOTA:-0}" = 1; then
  test "${PR178_SCOPED_N2:-0}" = 1
  CGO_ENABLED=1 go build -trimpath -o "$work/s2-mcp-quota-probe" ./scripts/s2_mcp_quota_probe.go
  CGO_ENABLED=1 go build -trimpath -o "$work/s2-native-guest-quota" ./scripts/s2_native_guest_quota_probe.go
  sh scripts/pr191_scoped_s2_quota.sh "$project" "$work/actor.receipt" "$first"
  exit 0
fi
if test "${P1B_S2_UPDATE_TRANSPORT:-0}" = 1; then
  test "${PR178_SCOPED_N2:-0}" = 1
  CGO_ENABLED=1 go build -trimpath -o "$work/s2-ack-loss-proxy" ./scripts/s2_ack_loss_proxy.go
  CGO_ENABLED=1 go build -trimpath -o "$work/s2-ack-loss-probe" ./scripts/s2_ack_loss_probe.go
  sudo env GITHUB_ACTIONS="$GITHUB_ACTIONS" RUNNER_ENVIRONMENT="$RUNNER_ENVIRONMENT" N2_EXACT_HEAD="$N2_EXACT_HEAD" python3 scripts/pr191_scoped_update_transport.py "$project" "$work/actor.receipt" "$first"
  exit 0
fi
if test "${P1B_S2_RETENTION:-0}" = 1; then
  test "${PR178_SCOPED_N2:-0}" = 1
  CGO_ENABLED=1 go build -trimpath -o "$work/s2-sqlite-fsync-probe" ./scripts/s2_sqlite_fsync_probe.go
  CGO_ENABLED=1 go build -trimpath -o "$work/s2-exec-gc-probe" ./scripts/s2_exec_gc_probe.go
  CGO_ENABLED=1 go build -trimpath -o "$work/s2-gc-delete-proxy" ./scripts/s2_gc_delete_proxy.go
  CGO_ENABLED=1 go build -trimpath -o "$work/s2-mcp-quota-probe" ./scripts/s2_mcp_quota_probe.go
  sh scripts/pr191_scoped_s2_retention.sh "$project" "$work/actor.receipt" "$first"
  exit 0
fi
if test "${P1B_S2_NATIVE:-0}" = 1; then
  test "${PR178_SCOPED_N2:-0}" = 1
  CGO_ENABLED=1 go build -trimpath -o "$work/s2-native-sdk-probe" ./scripts/s2_native_probe.go
  CGO_ENABLED=1 go build -trimpath -o "$work/s2-queued-cancel-seed" ./scripts/s2_queued_cancel_seed.go
  CGO_ENABLED=1 go build -trimpath -o "$work/s3-file-probe" ./scripts/s3_file_installed_probe.go
  file_runtime="$(sudo env GITHUB_ACTIONS="$GITHUB_ACTIONS" RUNNER_ENVIRONMENT="$RUNNER_ENVIRONMENT" python3 scripts/pr191_scoped_s2_native.py "$project" "$first" file-before)"
  for actor in file-admin file-peer; do
    (umask 077; sudo runuser -u boxweave -- "$installed" token-create -project "$project" -ttl 30m > "$work/$actor.receipt")
  done
  file_admin="$(sed -n 's/^id=\([^ ]*\).*/\1/p' "$work/file-admin.receipt")"
  file_peer="$(sed -n 's/^id=\([^ ]*\).*/\1/p' "$work/file-peer.receipt")"
  BW_S3_FILE_DISPOSABLE=approved-ephemeral-vm BW_S3_SCOPED_FILE_ONLY=1 \
    BW_S3_MCP_URL=http://127.0.0.1:18650/mcp BW_S3_ADMIN_TOKEN_FILE="$work/file-admin.receipt" \
    BW_S3_PEER_TOKEN_FILE="$work/file-peer.receipt" "$work/s3-file-probe"
  sudo env GITHUB_ACTIONS="$GITHUB_ACTIONS" RUNNER_ENVIRONMENT="$RUNNER_ENVIRONMENT" python3 scripts/pr191_scoped_s2_native.py "$project" "$first" file-after "$file_admin" "$file_peer" "$file_runtime"
  sh scripts/pr191_scoped_s2_native.sh "$project" "$work/actor.receipt" "$first" "$work/s2-native-sdk-probe" "$work/s2-queued-cancel-seed"
  exit 0
fi
if test "${P1B_S2_OLD_SDK:-0}" = 1; then
  test "${PR178_SCOPED_N2:-0}" = 1
  # Same independent old-SDK module recipe as accept_s2_native.sh.
  legacy_client_dir="$work/legacy-sdk-client"
  mkdir -m 0700 "$legacy_client_dir"
  sed '1,2d' scripts/s2_legacy_sdk_probe.go > "$legacy_client_dir/main.go"
  (
    cd "$legacy_client_dir"
    GOWORK=off go mod init boxweave-s2-legacy-client
    GOWORK=off go get github.com/modelcontextprotocol/go-sdk@v1.6.1
    GOWORK=off go mod tidy
    test "$(GOWORK=off go list -m -f '{{.Version}}' github.com/modelcontextprotocol/go-sdk)" = v1.6.1
    GOWORK=off CGO_ENABLED=0 go build -trimpath -o "$work/s2-legacy-sdk-probe" .
  )
  go version -m "$work/s2-legacy-sdk-probe" | grep -F 'github.com/modelcontextprotocol/go-sdk'
  echo P1B_SCOPED_OLD_SDK_PINNED_1_6_1=PASS
  CGO_ENABLED=1 go build -trimpath -o "$work/s2-native-sdk-probe" ./scripts/s2_native_probe.go
  CGO_ENABLED=1 go build -trimpath -o "$work/s2-bh018-atomic-probe" ./scripts/s2_bh018_atomic_mcp_probe.go
  CGO_ENABLED=1 go build -trimpath -o "$work/s4-oauth-probe" ./scripts/s4_oauth_installed_probe.go
  sudo env GITHUB_ACTIONS="$GITHUB_ACTIONS" RUNNER_ENVIRONMENT="$RUNNER_ENVIRONMENT" python3 scripts/pr191_scoped_sdk_compat.py "$project" "$work/actor.receipt" "$first" "$work/s2-legacy-sdk-probe" "$work/s2-native-sdk-probe" "$work/s2-bh018-atomic-probe" "$work/s4-oauth-probe"
  exit 0
fi
if test "${P1B_S2_MALFORMED_EXEC:-0}" = 1; then
  test "${PR178_SCOPED_N2:-0}" = 1
  CGO_ENABLED=1 go build -trimpath -o "$work/s2-malformed-exec-probe" ./scripts/s2_p2_malformed_exec_probe.go
  CGO_ENABLED=1 go build -trimpath -o "$work/s2-malformed-exec-proxy" ./scripts/s2_p2_malformed_exec_proxy.go
  sudo env GITHUB_ACTIONS="$GITHUB_ACTIONS" RUNNER_ENVIRONMENT="$RUNNER_ENVIRONMENT" N2_EXACT_HEAD="$N2_EXACT_HEAD" python3 scripts/pr191_scoped_malformed_exec.py "$project" "$work/actor.receipt" "$first"
  exit 0
fi

if test "${P1B_S2_OVERLAP:-0}" = 1; then
  test "${PR178_SCOPED_N2:-0}" = 1
  parent="$(mktemp -d -p /tmp bw-v1-s2-ghci.XXXXXX)"
  chmod 0711 "$parent"
  lab="$parent/p1-native-overlap"
  mkdir -m 0700 "$lab"
  BW_S2_OVERLAP_SCOPED=1 python3 scripts/s2_p1_build_overlap_overlay.py "$PWD/internal/state/lifecycle.go" "$lab"
  CGO_ENABLED=1 go build -trimpath -buildvcs=false -overlay="$lab/go-overlay.json" -ldflags "-X main.version=1.0.0-dev.n2-overlap -X main.commit=$commit" -o "$work/s2-scoped-overlap-service" ./cmd/boxweave
  CGO_ENABLED=1 go build -trimpath -o "$work/s2-scoped-overlap-sdk" ./scripts/s2_p1_native_create_delete_overlap_probe.go
  overlay_sha="$(sha256sum "$work/s2-scoped-overlap-service" | cut -d' ' -f1)"
  echo "P1B_SCOPED_OVERLAP_TEST_BINARY_SHA256=$overlay_sha"
  test -z "$(git status --porcelain)"
  sudo env GITHUB_ACTIONS="$GITHUB_ACTIONS" RUNNER_ENVIRONMENT="$RUNNER_ENVIRONMENT" N2_EXACT_HEAD="$N2_EXACT_HEAD" python3 scripts/pr191_scoped_overlap.py "$project" "$work/actor.receipt" "$first" "$lab" "$overlay_sha"
  exit 0
fi
if test -n "${P2_R3_OFFLINE:-}"; then
  test "${PR178_SCOPED_N2:-0}" = 1
  case "$P2_R3_OFFLINE" in
    original) CGO_ENABLED=1 go test -c -o "$work/p2-offline-original.test" ./internal/install
              chmod 0755 "$work/p2-offline-original.test" ;;
    empty|settled) ;;
    *) exit 1 ;;
  esac
  sudo env GITHUB_ACTIONS="$GITHUB_ACTIONS" RUNNER_ENVIRONMENT="$RUNNER_ENVIRONMENT" N2_EXACT_HEAD="$N2_EXACT_HEAD" python3 scripts/pr191_p2_offline.py "$project" "$work/actor.receipt" "$first" "$P2_R3_OFFLINE"
  exit 0
fi
if test "${P1B_S2_STOP_ACK:-0}" = 1; then
  test "${PR178_SCOPED_N2:-0}" = 1
  CGO_ENABLED=1 go build -trimpath -o "$work/s2-stop-delete-probe" ./scripts/s2_p1_stop_delete_probe.go
  CGO_ENABLED=1 go build -trimpath -o "$work/s2-stop-delete-proxy" ./scripts/s2_p1_stop_delete_proxy.go
  sudo env GITHUB_ACTIONS="$GITHUB_ACTIONS" RUNNER_ENVIRONMENT="$RUNNER_ENVIRONMENT" N2_EXACT_HEAD="$N2_EXACT_HEAD" python3 scripts/pr191_scoped_stop_ack.py "$project" "$work/actor.receipt" "$first"
  sudo env GITHUB_ACTIONS="$GITHUB_ACTIONS" RUNNER_ENVIRONMENT="$RUNNER_ENVIRONMENT" N2_EXACT_HEAD="$N2_EXACT_HEAD" python3 scripts/pr191_p2_offline.py --missing-ack "$project" "$work/actor.receipt" "$first"
  exit 0
fi
if test "${P1B_S2_EXEC_CRASH:-0}" = 1; then
  test "${PR178_SCOPED_N2:-0}" = 1
  CGO_ENABLED=1 go build -trimpath -o "$work/s2-crash-probe" ./scripts/s2_crash_probe.go
  sudo env GITHUB_ACTIONS="$GITHUB_ACTIONS" RUNNER_ENVIRONMENT="$RUNNER_ENVIRONMENT" python3 scripts/pr191_scoped_exec_crash.py "$project" "$work/actor.receipt" "$first" "$work/s2-crash-probe"
  exit 0
fi
if test -n "${P1B_UPDATE_ACK_WAL:-}"; then
  test "${PR178_SCOPED_N2:-0}" = 1
  CGO_ENABLED=1 go build -trimpath -o "$work/s2-p0-native-sqlite-probe" ./scripts/s2_p0_native_sqlite_probe.go
  CGO_ENABLED=1 go build -trimpath -o "$work/s2-p0-native-sqlite-proxy" ./scripts/s2_p0_native_sqlite_proxy.go
  sudo env GITHUB_ACTIONS="$GITHUB_ACTIONS" RUNNER_ENVIRONMENT="$RUNNER_ENVIRONMENT" N2_EXACT_HEAD="$N2_EXACT_HEAD" python3 scripts/pr191_scoped_update_ack_wal.py "$project" "$work/actor.receipt" "$first" "$P1B_UPDATE_ACK_WAL"
  exit 0
fi
if test -n "${P1B_WAL_CUT:-}"; then
  test "${PR178_SCOPED_N2:-0}" = 1
  sudo env GITHUB_ACTIONS="$GITHUB_ACTIONS" RUNNER_ENVIRONMENT="$RUNNER_ENVIRONMENT" python3 scripts/pr191_scoped_wal_cut.py "$project" "$work/actor.receipt" "$first" "$P1B_WAL_CUT"
  exit 0
fi
if test -n "${P1B_ACK_CUT:-}"; then
  test "${PR178_SCOPED_N2:-0}" = 1
  sudo env GITHUB_ACTIONS="$GITHUB_ACTIONS" RUNNER_ENVIRONMENT="$RUNNER_ENVIRONMENT" python3 scripts/pr191_scoped_ack_loss.py "$project" "$work/actor.receipt" "$first" "$P1B_ACK_CUT"
  # Unresolved original must be retained until this disposable VM ends.
  exit 0
fi
if test "${PR188_OFFLINE_RETIREMENT:-0}" = 1; then
  CGO_ENABLED=1 go test -c -o "$work/h2b-original.test" ./internal/install
  chmod 0755 "$work/h2b-original.test"
  sudo env RUNNER_ENVIRONMENT=github-hosted python3 scripts/pr188_h2b_offline.py "$project" "$work/actor.receipt" "$work/h2b-original.test"
  exit 0
fi
if test "${PR178_SCOPED_N2:-0}" = 1; then
  sudo python3 scripts/pr178_n2_scoped_lifecycle.py "$project" "$work/actor.receipt"
  echo PR178_N2_CLEAN_INSTALLED_LIFECYCLE_PASS
  if test "${PR182_SCOPED_RETIREMENT:-0}" = 1; then
    sudo env GITHUB_ACTIONS="$GITHUB_ACTIONS" RUNNER_ENVIRONMENT="$RUNNER_ENVIRONMENT" N2_EXACT_HEAD="$N2_EXACT_HEAD" python3 scripts/pr182_scoped_retirement.py "$project" "$work/actor.receipt" "$work/candidate-a" "$first"
    # Reuse the already-running second-install workloads on the PR candidate.
    # Controlled release producers retain their original installed artifact.
    if test -z "$release_version"; then
      sudo env GITHUB_ACTIONS="$GITHUB_ACTIONS" RUNNER_ENVIRONMENT="$RUNNER_ENVIRONMENT" N2_EXACT_HEAD="$N2_EXACT_HEAD" python3 scripts/pr203_forward_upgrade.py "$project" "$work/candidate-a" "$first" "$work/candidate-b" "$next"
    fi
    exit 0
  fi
  CGO_ENABLED=1 go build -trimpath -o "$work/s2-bound-create-probe" ./scripts/s2_p1_bound_create_receipt_fault_probe.go
  sudo env GITHUB_ACTIONS="$GITHUB_ACTIONS" RUNNER_ENVIRONMENT="$RUNNER_ENVIRONMENT" python3 scripts/pr191_scoped_lifecycle_recovery.py "$project" "$work/actor.receipt" "$first" "$work/s2-bound-create-probe"
  sudo python3 scripts/pr178_n3_scoped_peer.py "$project" "$work/actor.receipt"
  sudo python3 scripts/pr188_h1a_observe.py "$project" live
  sudo python3 scripts/pr188_h1b_plan.py "$project" live --negative-fixtures
  sudo "$installed" doctor -project "$project" > "$work/d2-scoped-active.json"
  python3 - "$work/d2-scoped-active.json" <<'D2ACTIVE'
import json,sys
x=json.load(open(sys.argv[1]));d=x["diagnostic"];p=d["root_policy"];l=d["ledger"]
assert d["installation"]["mode"]=="SCOPED_V2" and p["state"]=="OBSERVED" and p["kernel_guard"]=="OBSERVED",p
assert l["network_observed"] and x["project_capacity"]["owned"]>=4
assert d["scoped_ledger"]["retired"]>=1 and l["peer_capacity"]["active_directions"]>=3
assert p["sequence"]==l["peer_capacity"]["completed_ledger_events"] and p["active_directions"]==l["peer_capacity"]["active_directions"],(p,l["peer_capacity"])
assert "address_retirement" not in x and not any(i["code"]=="LEGACY_IPV4_RETIREMENT_PENDING" for i in d["issues"])
# A changing independent native inventory is never a false healthy count.
if d["native_inventory"]["state"]=="OBSERVED":
    assert d["native_inventory_info"]["owned"]>=4
else:
    assert d["native_inventory"]["state"] in ("UNVERIFIED","PARTIAL")
    if d["native_inventory"]["state"]=="UNVERIFIED": assert "native_inventory_info" not in d
print("PR177_D2_SCOPED_ACTIVE_RETIRED_DIAGNOSTIC=PASS",flush=True)
D2ACTIVE

  sudo python3 scripts/pr178_n4_native.py "$project" "$work/actor.receipt"
  sudo python3 scripts/pr178_n4_concurrent.py "$project" "$work/actor.receipt"
  sudo python3 scripts/pr178_n4_reincarnation.py "$project" "$work/actor.receipt"
  CGO_ENABLED=1 go test -c -o "$work/n4-partial.test" ./internal/install
  chmod 0755 "$work/n4-partial.test"
  sudo python3 scripts/pr177_d4_installed_recovery.py "$project" "$work/actor.receipt" "$work/n4-partial.test" SCOPED_V2
  # Deliberate incomplete native original is the LAST test, on a fresh
  # disposable GitHub runner only. Preserve its journal and resource locks.
  sudo systemctl stop boxweave.service
  sudo python3 scripts/pr178_n4_partial.py "$project" "$work/n4-partial.test" > "$work/n4-partial.log" || { cat "$work/n4-partial.log"; exit 1; }
  cat "$work/n4-partial.log"
  original="$(sed -n 's/.*PR178_N4_PARTIAL_ORIGINAL=\([0-9a-f]\{32\}\)$/\1/p' "$work/n4-partial.log")"
  test "${#original}" = 32
  (umask 077; sudo runuser -u boxweave -- "$installed" token-create -project "$project" -ttl 15m > "$work/n4-degraded.receipt")
  sudo python3 scripts/pr178_n4_degraded.py "$project" "$work/n4-degraded.receipt" "$original"
  d2_pid="$(sudo systemctl show boxweave.service -p MainPID --value)"
  d2_rc=0
  sudo "$installed" doctor -project "$project" > "$work/d2-scoped-degraded.json" || d2_rc=$?
  test "$d2_rc" -le 1
  python3 - "$work/d2-scoped-degraded.json" "$original" <<'D2DEGRADED'
import json,sys
x=json.load(open(sys.argv[1]));d=x["diagnostic"];p=d["root_policy"];l=d["ledger"]
assert d["mcp"]["state"]=="OBSERVED",d["mcp"]
assert p["state"]=="JOURNAL_INCOMPLETE_OR_UNVERIFIED" and p["kernel_guard"]!="OBSERVED",p
orig=next(v for v in l["active_operations"] if v["original_id"]==sys.argv[2])
assert orig["state"]=="UNKNOWN" and orig["claim_protection"]=="RETAINED" and orig["live_claims"]==5 and orig["recovery_route"]=="MCP_RECOVERY_INSPECTION_REQUIRED",orig
assert "address_retirement" not in x and any(i["code"]=="SCOPED_POLICY_JOURNAL_UNVERIFIED" for i in d["issues"])
print("PR177_D2_SCOPED_DEGRADED_DIAGNOSTIC=PASS",flush=True)
D2DEGRADED
  d3_issue="$(python3 -c 'import json,sys;d=json.load(open(sys.argv[1]))["diagnostic"];print(next(i["id"] for i in d["issues"] if i["code"]=="PROJECT_PEER_BARRIER" and i.get("original_id")==sys.argv[2]))' "$work/d2-scoped-degraded.json" "$original")"
  d3_rc=0
  sudo "$installed" recover --plan --issue "$d3_issue" -project "$project" > "$work/d3-scoped-degraded.json" || d3_rc=$?
  test "$d3_rc" = 1
  python3 - "$work/d3-scoped-degraded.json" "$original" <<'D3DEGRADED'
import json,sys
p=json.load(open(sys.argv[1]))
assert p["status"]=="BLOCKED_UNPROVEN" and p["original_id"]==sys.argv[2] and p["original_state"]=="UNKNOWN",p
assert p["claim_count"]==5 and not p["can_repair"] and not p["apply_available"] and not p["native_retried"] and "review_sha256" not in p,p
assert p["mcp_inspect"]["arguments"]=={"operation_id":sys.argv[2],"mode":"inspect"}
print("PR177_D3_INSTALLED_PARTIAL_ORIGINAL_PLAN_BLOCKED=PASS",flush=True)
D3DEGRADED
  d4_rc=0
  sudo "$installed" recover --apply --issue "$d3_issue" -project "$project" --approve-local --reviewer d4-ci --recovery-key d4-partial-blocked-key --confirm-review-sha256 "$(printf '%064d' 0)" < "$work/d3-scoped-degraded.json" || d4_rc=$?
  test "$d4_rc" = 1
  echo PR177_D4_INSTALLED_PARTIAL_APPLY_REFUSED=PASS
  # Existing authenticated degraded acceptance independently rechecks original
  # and exactly five claims; planning must not create a recovery receipt.
  sudo python3 scripts/pr178_n4_degraded.py "$project" "$work/n4-degraded.receipt" "$original"
  test "$d2_pid" = "$(sudo systemctl show boxweave.service -p MainPID --value)"

  exit 0
fi
sudo python3 scripts/n2_installed_lifecycle.py mcp-retry "$project" "$work/actor.receipt"
CGO_ENABLED=1 go test -c -o "$work/d4-legacy.test" ./internal/install
chmod 0755 "$work/d4-legacy.test"
sudo python3 scripts/pr177_d4_installed_recovery.py "$project" "$work/actor.receipt" "$work/d4-legacy.test" LEGACY

test -z "$(sudo incus list --all-projects -c n -f csv)"
unit_hash="$(sudo sha256sum /etc/systemd/system/boxweave-ipv4-retirement.service | cut -d' ' -f1)"
sudo "$installed" upgrade -project "$project" -source-binary "$work/candidate-b" -expect-sha256 "$next" -approve-local > "$work/upgrade.json"
test "$(sudo sha256sum "$installed" | cut -d' ' -f1)" = "$next"
sudo systemctl is-active --quiet boxweave-ipv4-retirement.service
test "$(sudo sha256sum /etc/systemd/system/boxweave-ipv4-retirement.service | cut -d' ' -f1)" = "$unit_hash"
sudo "$installed" rollback -project "$project" -approve-local > "$work/rollback.json"
test "$(sudo sha256sum "$installed" | cut -d' ' -f1)" = "$first"
sudo systemctl is-active --quiet boxweave.service
sudo systemctl is-active --quiet boxweave-ipv4-retirement.service
test "$(sudo sha256sum /etc/systemd/system/boxweave-ipv4-retirement.service | cut -d' ' -f1)" = "$unit_hash"
sudo "$installed" install-commit -project "$project" -approve-local >/dev/null
test ! -e /var/lib/boxweave-installer-backup
sudo python3 scripts/n2_installed_lifecycle.py mcp-read "$project" "$work/actor.receipt"
echo N2_SCHEMA6_UPGRADE_ROLLBACK=PASS
# Reproduce the historical third-party Project drift only in this clean CI VM.
# Change a harmless reviewed description, not a security setting. Restore it
# exactly before the existing full retirement acceptance.
test -z "$(sudo incus list --all-projects -c n -f csv)"
sudo sh uninstall.sh --plan --guided-full-plan --scope full --project "$project" > "$work/retirement-precheck.json"
python3 - "$work/retirement-precheck.json" <<'PRECHECK'
import json,sys
x=json.load(open(sys.argv[1]))
assert x["ready"] and x["native_retirement_precheck"]["ready"],x
assert x["native_retirement_precheck"]["reason"]=="OBSERVED"
PRECHECK
pid_before="$(sudo systemctl show -p MainPID --value boxweave.service)"
desc_before="$(sudo incus project get "$project" description --property)"
restore_desc() { sudo incus project set "$project" "description=$desc_before" --property; }
trap restore_desc EXIT
sudo incus project set "$project" 'description=BoxWeave isolated CI drift fixture' --property
if sudo sh uninstall.sh --plan --guided-full-plan --scope full --project "$project" > "$work/retirement-drift.log" 2>&1; then
  echo "native drift was accepted" >&2
  exit 1
fi
grep -Fq 'NATIVE_CONFIG_DRIFT' "$work/retirement-drift.log"
test "$(sudo systemctl show -p MainPID --value boxweave.service)" = "$pid_before"
sudo systemctl is-active --quiet boxweave.service
test ! -e /var/lib/boxweave-uninstall-v1-audit.json
restore_desc
trap - EXIT
test "$(sudo incus project get "$project" description --property)" = "$desc_before"
echo I3_LEGACY_DRIFT_REFUSED_BEFORE_RETIREMENT=PASS
python3 scripts/n2_installed_lifecycle.py tty-uninstall "$project"
test ! -e /var/lib/boxweave
test ! -e /usr/local/bin/boxweave
test ! -e /etc/systemd/system/boxweave.service
test ! -e /etc/systemd/system/boxweave-ipv4-retirement.service
test ! -e /run/boxweave-ipv4-retirement.sock
test ! -e /var/lib/boxweave-native-prereq-v1.json
sudo systemctl is-active --quiet incus.service
test -z "$(sudo incus list --all-projects -c n -f csv)"
sudo python3 - <<'PY'
import json,pathlib
x=json.load(open("/var/lib/boxweave-uninstall-v1-audit.json"))
assert x["status"]=="COMPLETE",x["status"]
result=x["result"]
assert result["outcome"]=="COMPLETE"
archive=pathlib.Path(result["retirement_archive"])
assert (archive/"boxweave-ipv4-retirement.service").is_file()
print("N2_FULL_UNINSTALL_PRESERVES_ARCHIVE=PASS",flush=True)
PY
rm -f "$work/actor.receipt"
# Same Host, original Incus daemon and restricted Project retained. Erase
# the reviewed completed Legacy archive, then install a fresh Scoped ledger.
sudo env RUNNER_ENVIRONMENT=github-hosted python3 scripts/pr188_h2c_purge.py "$project"
test ! -e /var/lib/boxweave-uninstall-v1-audit.json
test ! -e /var/lib/boxweave-retired
test ! -e /var/lib/boxweave-purge-v1.json
echo RC14_LEGACY_PURGE=PASS
incus_pid="$(sudo systemctl show incus.service -p MainPID --value)"
sudo sh install.sh --plan --scoped-peer-fresh --local-binary "$work/candidate-a" --sha256 "$first" > "$work/scoped-reinstall-plan.txt"
host="$(sed -n 's/^host_machine_id_sha256=//p' "$work/scoped-reinstall-plan.txt")"
review="$(sed -n 's/^scoped_fresh_review_sha256=//p' "$work/scoped-reinstall-plan.txt")"
sudo sh install.sh --apply --scoped-peer-fresh --project "$project" --local-binary "$work/candidate-a" --sha256 "$first" --confirm-host-sha256 "$host" --scoped-fresh-review-sha256 "$review"
sudo "$installed" install-status -project "$project" > "$work/reinstall-status.json"
sudo python3 - "$work/reinstall-status.json" <<'REINSTALL'
import json, sqlite3, sys
x=json.load(open(sys.argv[1]))
assert x["scoped_peer_mode"]=="SCOPED_PEER_FRESH_V2" and x["service_active"],x
db=sqlite3.connect("file:/var/lib/boxweave/ledger.sqlite?mode=ro",uri=True)
for table in ("owned_boxes","operations","peer_grants","forward_claims","network_bindings","network_address_fences"):
    assert db.execute("SELECT count(*) FROM "+table).fetchone()[0]==0,table
print("RC14_FRESH_LEDGER=PASS",flush=True)
REINSTALL
test "$incus_pid" = "$(sudo systemctl show incus.service -p MainPID --value)"
echo RC14_LEGACY_TO_SCOPED_REINSTALL=PASS
echo N2_CLEAN_INSTALLED_LIFECYCLE_PASS
