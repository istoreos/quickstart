#!/bin/sh
# Fixed production UI resume fixture, using COW children of the passed M4e VM only.
set -eu
qs_outer_boot=6a6f7699-8cb6-4dfd-9c8a-aff3bddf5807
qs_parent=/etc/quickstart/storage/m4-shared-entry-20261130
qs_dir=/etc/quickstart/storage/m4-shared-resume-20261130
qs_owner=quickstart-sandbox-shared-resume-20261130
[ "$(id -u)" = 0 ] && [ "$(cat /proc/sys/kernel/random/boot_id)" = "$qs_outer_boot" ] || exit 91
alive() {
 [ -f "$1" ] || return 1
 qs_pid=$(cat "$1")
 case "$qs_pid" in ''|*[!0-9]*) return 0;; esac
 [ -r "/proc/$qs_pid/stat" ] || return 1
 [ "$(awk '{print $3}' "/proc/$qs_pid/stat")" != Z ]
}
[ "$(cat "$qs_parent/owner")" = quickstart-sandbox-shared-entry-20261130 ] || exit 92
! alive "$qs_parent/qemu.pid" || { echo 'passed parent VM must shut down normally first' >&2; exit 93; }
case "${1:-}" in
 --prepare)
  [ ! -e "$qs_dir" ] && [ ! -L "$qs_dir" ] || exit 94
  sha256sum -c "$qs_parent/parent-sha256.txt" >/dev/null
  sha256sum -c "$qs_parent/previous-sha256.txt" >/dev/null
  mkdir -m 700 "$qs_dir"
  printf '%s\n' "$qs_owner" > "$qs_dir/owner"
  for qs_role in base nvme; do
   qs_file="$qs_parent/$qs_role.qcow2"
   [ -f "$qs_file" ] && [ ! -L "$qs_file" ] || exit 95
   sha256sum "$qs_file" >> "$qs_dir/passed-parent-sha256.txt"
   qemu-img create -f qcow2 -F qcow2 -b "$qs_file" "$qs_dir/$qs_role.qcow2"
  done
  cp "$qs_parent/vmlinuz" "$qs_dir/vmlinuz"
  sha256sum "$qs_dir/vmlinuz" > "$qs_dir/kernel-sha256.txt"
  echo 'new owned failure/recovery COW children prepared; passed parent preserved'
  ;;
 --start-with-source|--start-missing-source)
  [ -d "$qs_dir" ] && [ ! -L "$qs_dir" ] && [ "$(stat -c '%u:%a' "$qs_dir")" = 0:700 ] || exit 96
  [ "$(cat "$qs_dir/owner")" = "$qs_owner" ] || exit 96
  ! alive "$qs_dir/qemu.pid" || { echo 'owned lifecycle VM already running' >&2; exit 97; }
  sha256sum -c "$qs_parent/parent-sha256.txt" >/dev/null
  sha256sum -c "$qs_parent/previous-sha256.txt" >/dev/null
  sha256sum -c "$qs_dir/passed-parent-sha256.txt" >/dev/null
  sha256sum -c "$qs_dir/kernel-sha256.txt" >/dev/null
  for qs_file in base.qcow2 nvme.qcow2 vmlinuz; do [ -f "$qs_dir/$qs_file" ] && [ ! -L "$qs_dir/$qs_file" ] || exit 98; done
  set -- "$1"
  if [ "$1" = --start-with-source ]; then
   set -- -drive "file=$qs_dir/nvme.qcow2,if=none,id=root-target,format=qcow2" -device nvme,drive=root-target,serial=QS-M4E-ROOT-20261130
  else
   set --
  fi
  qemu-system-x86_64 -enable-kvm -m 512 -smp 2 -name quickstart-m4-shared-resume \
   -smbios type=1,serial=QS-M4-SHARED-RESUME-20261130 -pidfile "$qs_dir/qemu.pid" \
   -kernel "$qs_dir/vmlinuz" -append 'root=PARTUUID=fe638594-e6b3-fa9f-3a56-4d4f9cfc0302 rootwait console=ttyS0,115200n8 noinitrd' \
   -drive "file=$qs_dir/base.qcow2,if=none,id=base,format=qcow2" \
   -device ide-hd,drive=base,bus=ide.0,unit=0,serial=QS-M4E-BASE-20261130 \
   "$@" -netdev user,id=net0,restrict=on,hostfwd=tcp:127.0.0.1:23072-:22,hostfwd=tcp:127.0.0.1:23080-:80 \
   -device e1000,netdev=net0,mac=52:54:00:3d:0a:07 \
   -chardev "socket,id=serial,path=$qs_dir/serial.sock,server=on,wait=off,logfile=$qs_dir/serial-private.log,logappend=on" \
   -serial chardev:serial -display none -monitor none -daemonize
  echo 'owned lifecycle VM started; passed parents opened only as backing files'
  ;;
 *) echo 'usage: storage-sandbox-shared-resume-vm.sh --prepare | --start-with-source | --start-missing-source' >&2; exit 2;;
esac
