#!/bin/sh
# Explicit M07 VM fixture bootstrap only. No partition/format/erase commands.
# Run after storage-host-lab prepare, and after transferring the verified owner runtime.
set -eu
base=/mnt/quickstart-m07-3d0a/lighthost
tools=/etc/quickstart/storage/m07-3d0a-tools
[ "$(id -u)" = 0 ]
[ "$(findmnt -n -o FSTYPE /mnt/quickstart-m07-3d0a)" = ext4 ]
[ -f /etc/quickstart/storage/test-disks/m07-3d0a-management.img ]
[ -d "$base/releases/m07-native-r8/rootfs" ]
[ ! -e /etc/lighthost/runtime.env ]
[ ! -e "$base/current" ]
[ ! -e /etc/init.d/lighthost-incus ]
(cd "$base/releases/m07-native-r8/rootfs" && sha256sum -c "$tools/runtime-rootfs.sha256") > "$tools/runtime-verification.log"
chown -R 0:0 "$base/releases/m07-native-r8/rootfs"
# Complete the installed owner's documented postinst account setup.
grep -q '^lighthost:' /etc/group || groupadd --system lighthost
grep -q '^lighthost:' /etc/passwd || useradd --system --gid lighthost --home-dir /var/run/lighthost --shell /bin/false --no-create-home lighthost
ubusd_pids="$(pidof ubusd)"
[ -z "$ubusd_pids" ] || kill -HUP $ubusd_pids
chmod 755 "$base"
cp -p /etc/config/lighthost "$tools/lighthost-config-before"
cp -p /usr/bin/incus "$tools/incus-before"
ln -s releases/m07-native-r8/rootfs "$base/current"
printf '# Managed by LightHost M07 test bootstrap.\nLIGHTHOST_CURRENT_LINK=%s/current\nLIGHTHOST_STATE_DIR=%s/state\n' "$base" "$base" > /etc/lighthost/runtime.env
chmod 600 /etc/lighthost/runtime.env
[ -e /etc/subuid ] || printf 'root:1000000:1000000000\n' > /etc/subuid
[ -e /etc/subgid ] || printf 'root:1000000:1000000000\n' > /etc/subgid
# Bridge creation is a dedicated fixture, without changing br-lan or UCI network.
[ -d /sys/class/net/lighthost-lan/bridge ] || ip link add lighthost-lan type bridge
ip link set lighthost-lan up
# The existing native lxcfs has no Incus instances; avoid two owners mounting it.
/etc/init.d/lxcfs enabled && touch "$tools/native-lxcfs-was-enabled" || true
/etc/init.d/lxcfs stop
/etc/init.d/lxcfs disable
# Do not enable/start LightHost or Incus here; the production handoff must do it.
printf 'runtime-fixture-prepared\n'
