#!/bin/bash
# Fixed owned SSD artifact only; never patches a running system or old tree.
set -euo pipefail
qs_work=/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work
qs_dir=$qs_work/m4-restore-v2-20261201
test "$(cat "$qs_dir/.qs-firmware-owned")" = quickstart-root-restore-v2-20261201
test ! -e "$qs_dir/tree" && test ! -e "$qs_dir/rom-root-v2.squashfs"
test -f "$qs_dir/source-readonly.json"
# Device-node extraction and packing MUST share one fakeroot session.
fakeroot -- bash -euc '
 qs_work=/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work
 qs_dir=$qs_work/m4-restore-v2-20261201
 unsquashfs -no-progress -d "$qs_dir/tree" "$qs_work/m4-firmware/rom-original.squashfs"
 touch "$qs_dir/tree/.qs-firmware-owned"
 python3 scripts/firmware/root-sandbox-stage.py --root "$qs_dir/tree" --guard "$qs_work/bin/m4/guard-root-restore-v2-amd64" --thin-check "$qs_work/bin/m4/thin_check-static" --root-restore
 mksquashfs "$qs_dir/tree" "$qs_dir/rom-root-v2.squashfs" -noappend -no-progress -comp xz -b 262144 -Xbcj x86 -all-root -processors 2
 unsquashfs -ll "$qs_dir/rom-root-v2.squashfs" dev/console
'
python3 scripts/firmware/compose-sandbox-lab.py --source "$qs_work/m4-firmware/base-original.raw" --rom "$qs_dir/rom-root-v2.squashfs" --output "$qs_dir/base-v2.raw" > "$qs_dir/compose.json"
