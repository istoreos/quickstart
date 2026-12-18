#!/bin/sh
# Fixed-scope VM test composition. No device formatting; temporary VM preview.
set -eu
tools=/etc/quickstart/storage/m10-3d0a-tools
base=/mnt/quickstart-m07-3d0a/lighthost
release=$base/releases/m10-3d0a-vm-r8
[ "$(id -u)" = 0 ]
[ "$(blkid -s UUID -o value "$(findmnt -n -o SOURCE /mnt/quickstart-m07-3d0a)")" = 937f5bb8-9827-4809-ba8f-17a605c73175 ]
[ "$(readlink "$base/current")" = releases/m07-native-r8/rootfs ]
[ "$(sha256sum "$tools/m10-vm-runtime.tar" | cut -d ' ' -f 1)" = 32b5a572e852648beffa5e77186fa4a7af16066d66809bf46c5b83594dca0377 ]
[ ! -e "$release" ]
[ ! -e "$tools/lighthost-config-before-guest" ]
[ ! -e "$tools/guard-before-guest" ]
umask 077
mkdir "$release"
cp -a "$base/releases/m07-native-r8/rootfs" "$release/rootfs"
tar -C "$release/rootfs" -xf "$tools/m10-vm-runtime.tar"
# This manifest describes installed components and keeps the product disabled.
# Native readiness and the actual VM journey still have to qualify this pair.
cat > "$release/release.env" <<'EOF'
LIGHTHOST_RELEASE_ID=m10-3d0a-vm-r8-test-composition
LIGHTHOST_VM_RUNTIME_INCLUDED=1
LIGHTHOST_VM_PRODUCT_ENABLED=0
LIGHTHOST_TEST_COMPOSITION=1
LIGHTHOST_VM_COMPONENT=qemu-9.1.3-r1-incus-agent-6.0.6-r1-x86_64-s5f0.4
EOF
chown -R 0:0 "$release"
chmod 0755 "$release" "$release/rootfs"
chmod 0644 "$release/release.env"
cp -p /etc/config/lighthost "$tools/lighthost-config-before-guest"
cp -p /usr/libexec/quickstart-storage-guard "$tools/guard-before-guest"
cp -p /etc/hotplug.d/block/10-mount "$tools/10-mount-before-guest"
cp "$tools/quickstart-storage-guard-guest" /usr/libexec/quickstart-storage-guard
chmod 0755 /usr/libexec/quickstart-storage-guard
cp "$tools/10-mount-guest" /etc/hotplug.d/block/10-mount
chmod 0644 /etc/hotplug.d/block/10-mount
/usr/libexec/quickstart-storage-guard hotplug-version
/etc/init.d/lighthost stop
/etc/init.d/lighthost-incus stop
ln -s releases/m10-3d0a-vm-r8/rootfs "$base/current.m10-guest"
mv -T "$base/current.m10-guest" "$base/current"
# This temporarily enables preview plus the root-only acceptance endpoint.
# Restore the original config after establishing the fixture. Product flag stays 0.
uci set lighthost.@lighthost[0].vm_workflow_enabled=1
uci commit lighthost
/etc/init.d/lighthost-incus start
/etc/init.d/lighthost start
printf 'test-vm-runtime-composition-installed-public-product-disabled\n'
