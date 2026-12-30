#!/bin/sh
# Disposable client for the isolated lh_test_lan on the iStoreOS 25 VM.
# It changes only a network namespace and a veth pair. UCI is never touched.
set -eu

namespace=lh-lan-test
bridge=br-lh-test
host_link=lh-test-host
client_link=lh-test-peer
dhcp_script=/tmp/lh-lan-test-udhcpc.sh

present() { ip netns list | grep -q "^${namespace} "; }

case "${1:-}" in
  up)
    if present; then
      echo "$namespace is already up"
      exit 0
    fi
    if ! ip link show "$bridge" >/dev/null 2>&1; then
      echo "$bridge is missing; start the lh_test_lan network first" >&2
      exit 1
    fi
    ip netns add "$namespace"
    trap 'ip netns del "$namespace" 2>/dev/null || true' 0 1 2 15
    ip link add "$host_link" type veth peer name "$client_link"
    ip link set "$client_link" netns "$namespace"
    ip link set "$host_link" master "$bridge"
    ip link set "$host_link" up
    ip link set "$bridge" up
    ip netns exec "$namespace" ip link set lo up
    ip netns exec "$namespace" ip link set "$client_link" up
    cat > "$dhcp_script" <<'DHCP'
#!/bin/sh
case "$1" in
  bound|renew)
    ip -4 addr flush dev "$interface"
    ip -4 addr add "$ip/24" dev "$interface"
    ip -4 route replace default via "${router%% *}" dev "$interface"
    printf 'ip=%s gateway=%s dns=%s\n' "$ip" "$router" "$dns" > /tmp/lh-lan-test-lease
    ;;
esac
DHCP
    chmod 700 "$dhcp_script"
    ip netns exec "$namespace" udhcpc -i "$client_link" -s "$dhcp_script" -n -q -f -t 4 -T 2
    trap - 0 1 2 15
    cat /tmp/lh-lan-test-lease
    ;;
  down)
    ip netns del "$namespace" 2>/dev/null || true
    ip link del "$host_link" 2>/dev/null || true
    rm -f "$dhcp_script" /tmp/lh-lan-test-lease
    ;;
  status)
    if ! present; then
      echo "$namespace is down"
      exit 1
    fi
    ip netns exec "$namespace" ip -br -4 addr show "$client_link"
    ip netns exec "$namespace" ip -4 route
    ;;
  *)
    echo "Usage: $0 up|down|status" >&2
    exit 2
    ;;
esac
