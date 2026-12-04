#!/bin/sh
# Runs only via box_exec inside the MCP-created unprivileged L1, never with
# a parent Incus socket. All binary/script bytes are SHA256-bound.
set -eu
# No current Legacy fallback, including an accidentally omitted selector.
test "${P1B_S25_SCOPED:-0}" = 1
export DEBIAN_FRONTEND=noninteractive
umask 077
stage="$1"; binary_sha="$2"; agent_sha="$3"; package_proxy="$4"; simwan_sha="$5"
test "$(id -u)" = 0
test ! -e /var/lib/incus
test ! -e /var/lib/boxweave
 test "$#" = 11
 test "$(hostname)" = bw-s25-mcp-l1
 awk '$5 ~ /^\/(var\/lib|run)\/incus(\/|$)/ {bad=1} END {exit bad}' /proc/self/mountinfo
 curl -fsSL --max-time 60 "$stage/pr191_s25_scoped_setup.sh" -o /root/pr191_s25_scoped_setup.sh
 echo "$6  /root/pr191_s25_scoped_setup.sh" | sha256sum -c -
 curl -fsSL --max-time 60 "$stage/s25-install.sh" -o /root/s25-install.sh
 echo "$7  /root/s25-install.sh" | sha256sum -c -
 export BW_S25_INSTALL_SHA="$7" BW_S25_SETUP_LAYER=inner BW_S25_ALLOWED_NESTED=1 P1B_S25_SCOPED=1
. /etc/os-release
test "$ID" = ubuntu && test "$VERSION_ID" = 24.04
echo S25_INNER_GUEST_START=PASS

curl -fsSL --retry 2 --max-time 90 "$stage/boxweave" -o /tmp/s25-v1
echo "$binary_sha  /tmp/s25-v1" | sha256sum -c -
curl -fsSL --retry 2 --max-time 90 "$stage/s25-lab-agent" -o /tmp/s25-agent
echo "$agent_sha  /tmp/s25-agent" | sha256sum -c -
install -m 0755 /tmp/s25-v1 /usr/local/bin/boxweave-s25-candidate
install -m 0755 /tmp/s25-agent /usr/local/bin/s25-lab-agent
curl -fsSL --retry 2 --max-time 60 "$stage/s25_simwan6.py" -o /tmp/s25_simwan6.py
echo "$simwan_sha  /tmp/s25_simwan6.py" | sha256sum -c -
install -m 0755 /tmp/s25_simwan6.py /root/s25_simwan6.py
echo S25_INNER_EXACT_BINARY_TRANSFER=PASS

# Direct public WAN is a distinct test; a LAB-only relay cannot turn its
# failure into a claimed native packet-acceptance PASS.
echo "S25_INNER_IPV4_DEFAULT_ROUTE=$(ip -4 route show default | head -1)"
echo "S25_INNER_IPV6_DEFAULT_ROUTE=$(ip -6 route show default | head -1)"
if curl -4 -fsSI --connect-timeout 3 --max-time 7 https://pkgs.zabbly.com/key.asc >/dev/null 2>&1; then
 echo S25_INNER_DIRECT_HTTPS=PASS
else
 echo S25_INNER_DIRECT_HTTPS=BLOCKED
fi
case "$package_proxy" in
 http://10.*:18466|http://172.*:18466|http://192.168.*:18466) ;;
 *) echo S25_INNER_UNAPPROVED_PACKAGE_PROXY >&2; exit 60;;
esac
export https_proxy="$package_proxy" HTTPS_PROXY="$package_proxy"
export http_proxy="$package_proxy" HTTP_PROXY="$package_proxy"
export no_proxy=localhost,127.0.0.1 NO_PROXY=localhost,127.0.0.1
gateway="$(printf '%s' "$stage" | sed -E 's#^http://([^:/]+):[0-9]+$#\1#')"
export no_proxy="$no_proxy,$gateway" NO_PROXY="$NO_PROXY,$gateway"
if ! curl -4 -fsSI --connect-timeout 5 --max-time 20 https://pkgs.zabbly.com/key.asc >/dev/null 2>&1; then
 echo S25_INNER_SCOPED_PACKAGE_HTTPS=BLOCKED >&2; exit 62
fi
echo S25_INNER_SCOPED_PACKAGE_HTTPS=PASS
printf 'Acquire::ForceIPv4 "true";\n' > /etc/apt/apt.conf.d/99-s25-ipv4
printf 'Acquire::https::Proxy "%s";\n' "$package_proxy" > /etc/apt/apt.conf.d/98-s25-relay
# Ubuntu 24.04 images may use either legacy /etc/apt/sources.list
# (verified in actual L1 native guest) or deb822 ubuntu.sources.
for sources in /etc/apt/sources.list /etc/apt/sources.list.d/ubuntu.sources; do
 [ ! -f "$sources" ] && continue
 sed -i -e 's#http://archive.ubuntu.com#https://archive.ubuntu.com#g' \
  -e 's#http://security.ubuntu.com#https://security.ubuntu.com#g' \
  "$sources"
done
if grep -ER '^(deb |URIs:).*http://' /etc/apt/sources.list /etc/apt/sources.list.d 2>/dev/null; then
 echo S25_INNER_APT_PLAINTEXT_SOURCE_REFUSED >&2
 exit 63
fi
echo S25_INNER_HTTPS_ONLY_APT_SOURCES=PASS
# Retry only the signed index refresh, not package installation, bootstrap,
# or the enclosing original Exec. Mirror publication can race Release.
# APT must reject every failed index refresh, including partial updates.
s25_update_indices() {
    log="$(mktemp /tmp/s25-apt-index.XXXXXX)"
    attempt=1
    while :; do
        if LC_ALL=C apt-get -o APT::Update::Error-Mode=any -o Acquire::By-Hash=true -o Acquire::Retries=2 update -qq >"$log" 2>&1; then
            cat "$log"
            rm -f "$log"
            echo "S25_INNER_SIGNED_INDEX_REFRESH=PASS attempt=$attempt"
            return 0
        fi
        cat "$log" >&2
        if [ "$attempt" -ge 3 ] || ! grep -Eq 'File has unexpected size|Hash Sum mismatch' "$log" ||
           grep -Eiq 'NO_PUBKEY|EXPKEYSIG|BADSIG|not signed|signature verification|invalid signature|certificate verification' "$log"; then
            rm -f "$log"
            return 1
        fi
        echo "S25_INNER_SIGNED_INDEX_MIRROR_RACE attempt=$attempt" >&2
        attempt=$((attempt+1))
        sleep 10
    done
}
s25_update_indices
apt-get install -y --no-install-recommends ca-certificates curl gpg git openssl iproute2 python3 nftables conntrack dnsmasq-base >/dev/null
curl -fsSL --noproxy "*" --max-time 60 "$stage/pr191_ci_apt_sources.py" -o /root/pr191_ci_apt_sources.py
printf '%s  %s\n' "${11}" /root/pr191_ci_apt_sources.py | sha256sum -c -
curl -fsSL --retry 2 --max-time 40 https://pkgs.zabbly.com/key.asc -o /tmp/s25-zabbly.asc
python3 /root/pr191_ci_apt_sources.py verify-incus-key /tmp/s25-zabbly.asc
install -d -m 0755 /etc/apt/keyrings
install -m 0644 /tmp/s25-zabbly.asc /etc/apt/keyrings/s25-zabbly.asc
cat > /etc/apt/sources.list.d/s25-zabbly.sources <<'S25_SIGNED_APT'
Enabled: yes
Types: deb
URIs: https://pkgs.zabbly.com/incus/stable
Suites: noble
Components: main
Architectures: amd64
Signed-By: /etc/apt/keyrings/s25-zabbly.asc
S25_SIGNED_APT
s25_update_indices
pkg="$(python3 /root/pr191_ci_apt_sources.py incus-package)"
echo "S25_INNER_INCUS_APT=$pkg"
test -n "$pkg"
 sh /root/pr191_s25_scoped_setup.sh bootstrap /usr/local/bin/boxweave-s25-candidate "$binary_sha" "$pkg" /root
test -z "$(incus list --all-projects --format csv -c n)"
# Incus image copy default pull is performed by the TARGET daemon,
# not necessarily by the incus CLI. Configure only the fresh, exclusively
# nested LAB daemon to reach the same constrained public HTTPS hosts.
incus config set core.proxy_https="$package_proxy"
test "$(incus config get core.proxy_https)" = "$package_proxy"
echo S25_INNER_INCUS_DAEMON_SCOPED_HTTPS_PROXY=PASS
echo S25_INNER_PINNED_INCUS_DAEMON=PASS

uid="$(id -u boxweave)"
project="user-$uid"
runuser -u boxweave -- env -u INCUS_CONF -u INCUS_CONFIG_DIR -u XDG_CONFIG_HOME \
  HOME=/home/boxweave XDG_CONFIG_HOME=/home/boxweave/.config \
  incus project list --format csv >/dev/null
test "$(incus project get "$project" restricted)" = true
if runuser -u boxweave -- env -u INCUS_CONF -u INCUS_CONFIG_DIR -u XDG_CONFIG_HOME \
  HOME=/home/boxweave XDG_CONFIG_HOME=/home/boxweave/.config \
  incus project show default >/dev/null 2>&1; then
 echo S25_FAIL_FOREIGN_INNER_PROJECT_VISIBLE >&2
 exit 51
fi
echo S25_INNER_FOREIGN_PROJECT_DENIED=PASS
 image_fingerprint="$8"; meta_sha="$9"; root_sha="${10}"
 for digest in "$image_fingerprint" "$meta_sha" "$root_sha"; do
   printf '%s\n' "$digest" | grep -Ex '[0-9a-f]{64}' >/dev/null
 done
 mkdir -m 0700 /root/s25-image
 curl -fsSL --noproxy '*' --max-time 120 "$stage/s25-ubuntu.meta" -o /root/s25-image/meta
 curl -fsSL --noproxy '*' --max-time 240 "$stage/s25-ubuntu.meta.root" -o /root/s25-image/rootfs
 printf '%s  %s\n' "$meta_sha" /root/s25-image/meta "$root_sha" /root/s25-image/rootfs | sha256sum -c -
 test "$(cat /root/s25-image/meta /root/s25-image/rootfs | sha256sum | cut -d' ' -f1)" = "$image_fingerprint"
 test "$(incus image list --project "$project" --format csv -c F)" = ""
 incus image import /root/s25-image/meta /root/s25-image/rootfs --project "$project" --alias boxweave-ubuntu-24.04 >/dev/null
 actual="$(incus query "/1.0/images/aliases/boxweave-ubuntu-24.04?project=$project" | python3 -c 'import json,sys;print(json.load(sys.stdin)["target"])')"
 test "$actual" = "$image_fingerprint"
 printf '%s\n' "$image_fingerprint" > /root/s25-image/fingerprint
 echo P1B_S25_INNER_EXACT_IMAGE_IMPORTED=PASS
echo S25_INNER_IMAGE_READY=PASS
net="incusbr-$uid"
incus network show "$net" >/dev/null

candidate=/usr/local/bin/boxweave-s25-candidate
 sh /root/pr191_s25_scoped_setup.sh install "$candidate" "$binary_sha" "$project" /root
for name in admin1 admin2 peer; do
 runuser -u boxweave -- env -u INCUS_CONF -u INCUS_CONFIG_DIR -u XDG_CONFIG_HOME \
  HOME=/home/boxweave XDG_CONFIG_HOME=/home/boxweave/.config \
  /usr/local/bin/boxweave token-create > "/root/s25-$name.secret"
 chmod 0600 "/root/s25-$name.secret"
done
# Doctor is observation-only. Explicit token creation initializes the ledger;
# activate the exact staged service before checking installed readiness.
runuser -u boxweave -- env -u INCUS_CONF -u INCUS_CONFIG_DIR -u XDG_CONFIG_HOME \
  HOME=/home/boxweave XDG_CONFIG_HOME=/home/boxweave/.config \
  /usr/local/bin/boxweave doctor -project "$project" > /root/s25-doctor.json || {
 python3 - <<'S25_INNER_DOCTOR_FAILURE'
import json
s=json.load(open("/root/s25-doctor.json"))
d=s.get("diagnostic",{})
print("S25_INNER_DOCTOR_FAILED", {k:d.get(k,{}).get("reason") for k in ("database","native","mcp")}, "native_error",s.get("native",{}).get("error_class"))
S25_INNER_DOCTOR_FAILURE
 exit 1
}
python3 - <<'S25_INNER_DOCTOR_ASSERT'
import json
s=json.load(open("/root/s25-doctor.json"))
assert s["ready"] and s["native"]["ready"],s
S25_INNER_DOCTOR_ASSERT
systemctl is-active --quiet boxweave.service
curl -sS -o /dev/null -w '%{http_code}' --max-time 5 \
 -X POST http://127.0.0.1:18650/mcp -H 'Content-Type: application/json' -d '{}' | grep -qx 401
echo S25_INNER_EXACT_V1_SERVICE_LOOPBACK=PASS

# A separate routed IPv6 HTTPS upstream within this isolated unprivileged L1.
# Do not use the L0 bridge gateway as a simulated Internet endpoint.
BW_S25_SIMWAN_LAB=1 python3 /root/s25_simwan6.py start --bridge "$net" --workdir /root/s25simwan6
export BW_S25_SIMWAN6_CERT_FILE=/root/s25simwan6/simwan6.crt
export BW_S25_SIMWAN6_URL='https://[2001:db8:25:2026::2]:18479/witness'
echo S25_INNER_SIMWAN6_TLS_NAMESPACE_READY=PASS

export BW_S25_ALLOWED_NESTED=1 BW_S25_INNER=1
export BW_S25_URL=http://127.0.0.1:18650/mcp
export BW_S25_ADMIN1_FILE=/root/s25-admin1.secret
export BW_S25_ADMIN2_FILE=/root/s25-admin2.secret
export BW_S25_PEER_FILE=/root/s25-peer.secret
export BW_S25_CHECKPOINT=/root/s25-inner-checkpoint.json
/usr/local/bin/s25-lab-agent admit
/usr/local/bin/s25-lab-agent recover
/usr/local/bin/s25-lab-agent nested-exec
/usr/local/bin/s25-lab-agent wan6
echo S25_INNER_READY=PASS
