#!/bin/sh
# Fixed disposable first-enable fixture. Only regular owned QEMU images attach.
set -eu
qs_dir=/etc/quickstart/storage/m4-shared-entry-20261130
qs_parent=/etc/quickstart/storage/m4-isolated-20261130
qs_previous=/etc/quickstart/storage/m4-laterboot-20261130
qs_owner=quickstart-sandbox-shared-entry-20261130
[ "$(id -u)" = 0 ] && [ "$(cat /proc/sys/kernel/random/boot_id)" = 6a6f7699-8cb6-4dfd-9c8a-aff3bddf5807 ] || exit 91
alive() {
 [ -f "$1" ] || return 1
 qs_pid=$(cat "$1")
 case "$qs_pid" in ''|*[!0-9]*) return 0;; esac
 [ -r "/proc/$qs_pid/stat" ] || return 1
 [ "$(awk '{print $3}' "/proc/$qs_pid/stat")" != Z ]
}
[ "$(cat "$qs_parent/owner")" = quickstart-sandbox-m4-20261130 ] || exit 92
! alive "$qs_parent/qemu.pid" && ! alive "$qs_previous/qemu.pid" || { echo 'previous owned guests must shut down normally first' >&2; exit 93; }
case "${1:-}" in
 --prepare)
  [ ! -e "$qs_dir" ] && [ ! -L "$qs_dir" ] || exit 94
  [ "$(df -Pk /etc/quickstart/storage | awk 'NR==2 {print $4}')" -ge 786432 ] || exit 95
  [ "$(sha256sum "$qs_parent/base.qcow2" | awk '{print $1}')" = c8a5d9bf2501955b0c2d8a8221165491568058e9682a95e077e59cacaf1977da ] || exit 96
  mkdir -m 700 "$qs_dir"
  printf '%s\n' "$qs_owner" > "$qs_dir/owner"
  sha256sum "$qs_parent/base.qcow2" > "$qs_dir/parent-sha256.txt"
  for qs_role in base source nvme; do sha256sum "$qs_previous/$qs_role.qcow2" >> "$qs_dir/previous-sha256.txt"; done
  cp "$qs_parent/vmlinuz" "$qs_dir/vmlinuz"
  sha256sum "$qs_dir/vmlinuz" > "$qs_dir/kernel-sha256.txt"
  qemu-img create -f qcow2 "$qs_dir/nvme.qcow2" 8G
  echo 'new owned directory and blank NVMe prepared; reviewed ROM-only base delta must be transferred separately'
  ;;
 --start)
  [ -d "$qs_dir" ] && [ ! -L "$qs_dir" ] && [ "$(stat -c '%u:%a' "$qs_dir")" = 0:700 ] || exit 97
  [ "$(cat "$qs_dir/owner")" = "$qs_owner" ] && ! alive "$qs_dir/qemu.pid" || exit 97
  sha256sum -c "$qs_dir/parent-sha256.txt" >/dev/null
  sha256sum -c "$qs_dir/previous-sha256.txt" >/dev/null
  sha256sum -c "$qs_dir/kernel-sha256.txt" >/dev/null
  sha256sum -c "$qs_dir/base-sha256.txt" >/dev/null
  for qs_file in base.qcow2 nvme.qcow2 vmlinuz; do [ -f "$qs_dir/$qs_file" ] && [ ! -L "$qs_dir/$qs_file" ] || exit 98; done
  qemu-system-x86_64 -enable-kvm -m 512 -smp 2 -name quickstart-m4-shared-entry \
   -smbios type=1,serial=QS-M4-SHARED-ENTRY-20261130 -pidfile "$qs_dir/qemu.pid" \
   -kernel "$qs_dir/vmlinuz" -append 'root=PARTUUID=fe638594-e6b3-fa9f-3a56-4d4f9cfc0302 rootwait console=ttyS0,115200n8 noinitrd' \
   -drive "file=$qs_dir/base.qcow2,if=none,id=base,format=qcow2" \
   -device ide-hd,drive=base,bus=ide.0,unit=0,serial=QS-M4E-BASE-20261130 \
   -drive "file=$qs_dir/nvme.qcow2,if=none,id=root-target,format=qcow2" \
   -device nvme,drive=root-target,serial=QS-M4E-ROOT-20261130 \
   -netdev user,id=net0,restrict=on,hostfwd=tcp:127.0.0.1:23072-:22,hostfwd=tcp:127.0.0.1:23080-:80 \
   -device e1000,netdev=net0,mac=52:54:00:3d:0a:06 \
   -chardev "socket,id=serial,path=$qs_dir/serial.sock,server=on,wait=off,logfile=$qs_dir/serial-private.log,logappend=on" \
   -serial chardev:serial -display none -monitor none -daemonize
  echo 'owned shared-entry VM started; previous results and parent retained as read-only backing'
  ;;
 *) echo 'usage: storage-sandbox-shared-entry-vm.sh --prepare | --start' >&2; exit 2;;
esac
