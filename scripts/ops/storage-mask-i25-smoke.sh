#!/bin/sh
# Run only on the designated iStoreOS 25 test device. The image is disposable;
# the script never formats a real disk or changes firmware hotplug files.
set -eu

probe=/tmp/storage-mask-probe-i25
carrier=/mnt/nvme0n1-4/quickstart-lvm-test-20261224-r1
work=$(mktemp -d "$carrier/mask-smoke.XXXXXX")
loop=
cleanup() {
	"$probe" recover >/dev/null 2>&1 || :
	[ -z "$loop" ] || losetup -d "$loop" || :
	rm -rf "$work"
}
trap cleanup EXIT INT TERM

test -x "$probe"
test ! -e /run/quickstart/hotplug-mask.json
! grep -F ' /etc/hotplug.d/block ' /proc/1/mountinfo
sha256sum /etc/hotplug.d/block/* > "$work/scripts.sha256"
dd if=/dev/zero of="$work/image" bs=1M count=0 seek=16
loop=$(losetup -f --show "$work/image")
name=${loop##*/}

"$probe" "$name"
sha256sum -c "$work/scripts.sha256"

set +e
"$probe" "$name" crash
status=$?
set -e
test "$status" -eq 42
for i in $(seq 1 100); do
	if [ ! -e /run/quickstart/hotplug-mask.json ] && ! grep -F ' /etc/hotplug.d/block ' /proc/1/mountinfo; then
		break
	fi
	sleep 1
done
test ! -e /run/quickstart/hotplug-mask.json
! grep -F ' /etc/hotplug.d/block ' /proc/1/mountinfo
sha256sum -c "$work/scripts.sha256"

set +e
"$probe" "$name" crash-child
status=$?
set -e
test "$status" -eq 42
sleep 1
test -e /run/quickstart/hotplug-mask.json
grep -F ' /etc/hotplug.d/block ' /proc/1/mountinfo >/dev/null
for i in $(seq 1 100); do
	if [ ! -e /run/quickstart/hotplug-mask.json ] && ! grep -F ' /etc/hotplug.d/block ' /proc/1/mountinfo; then
		break
	fi
	sleep 1
done
test ! -e /run/quickstart/hotplug-mask.json
! grep -F ' /etc/hotplug.d/block ' /proc/1/mountinfo
sha256sum -c "$work/scripts.sha256"
echo HOTPLUG_MASK_SMOKE_PASS
