#!/bin/sh
# Disposable nested VM only. Never attaches or writes a host block device.
set -eu
task_label=quickstart-sandbox-m4-20261130
task_dir=/etc/quickstart/storage/m4-isolated-20261130
source_dir=/etc/quickstart/storage/m3-isolated-20261130
outer_boot=6a6f7699-8cb6-4dfd-9c8a-aff3bddf5807
[ "$(id -u)" = 0 ] && [ "$(cat /proc/sys/kernel/random/boot_id)" = "$outer_boot" ] || exit 91

alive() {
 [ -f "$1" ] || return 1
 qs_pid=$(cat "$1")
 case "$qs_pid" in ''|*[!0-9]*) return 0;; esac
 [ -r "/proc/$qs_pid/stat" ] || return 1
 [ "$(awk '{print $3}' "/proc/$qs_pid/stat")" != Z ]
}

case "${1:-}" in
 --prepare-extra1)
  [ "$(cat "$task_dir/owner")" = "$task_label" ] && ! alive "$task_dir/qemu.pid" || exit 99
  [ "$(stat -c '%u:%a' "$task_dir")" = 0:700 ] || exit 99
  for qs_phase in diagnosis final; do
   for qs_role in base source nvme; do
    [ ! -e "$task_dir/$qs_role-extra1-$qs_phase.qcow2" ] && [ ! -L "$task_dir/$qs_role-extra1-$qs_phase.qcow2" ] || exit 99
   done
  done
  [ ! -e "$task_dir/extra1-original-sha256.txt" ] || exit 99
  for qs_file in base-boot-preserved-r4.qcow2 source.qcow2 nvme.qcow2; do
   [ -f "$task_dir/$qs_file" ] && [ ! -L "$task_dir/$qs_file" ] || exit 99
  done
  sha256sum "$task_dir/base-boot-preserved-r4.qcow2" "$task_dir/source.qcow2" "$task_dir/nvme.qcow2" > "$task_dir/extra1-original-sha256.txt"
  for qs_phase in diagnosis final; do
   for qs_role in base source nvme; do
    qs_parent="$qs_role.qcow2"
    [ "$qs_role" != base ] || qs_parent=base-boot-preserved-r4.qcow2
    qemu-img create -f qcow2 -F qcow2 -b "$task_dir/$qs_parent" "$task_dir/$qs_role-extra1-$qs_phase.qcow2"
   done
  done
  echo 'independent diagnosis/final COW copies created; originals remain backing only'
  ;;
 --prepare)
  # The source must have shut down normally. qemu-img keeps its own source
  # image locking enabled as a second check; never pass --force-share/-U.
  qs_wait=0
  while alive "$source_dir/qemu.pid"; do
   [ "$qs_wait" -lt 30 ] || { echo 'source VM still running' >&2; exit 92; }
   qs_wait=$((qs_wait+1)); sleep 1
  done
  [ ! -e "$task_dir" ] && [ ! -L "$task_dir" ] || exit 93
  [ "$(df -Pk /etc/quickstart/storage | awk 'NR==2 {print $4}')" -ge 5242880 ] || exit 94
  mkdir -m 700 "$task_dir"
  printf '%s\n' "$task_label" > "$task_dir/owner"
  qemu-img convert -f qcow2 -O qcow2 "$source_dir/base.qcow2" "$task_dir/base.qcow2"
  qemu-img convert -f qcow2 -O qcow2 "$source_dir/source.qcow2" "$task_dir/source.qcow2"
  cp "$source_dir/vmlinuz" "$task_dir/vmlinuz"
  qemu-img create -f qcow2 "$task_dir/nvme.qcow2" 8G
  sha256sum "$task_dir/base.qcow2" "$task_dir/source.qcow2" "$task_dir/vmlinuz" > "$task_dir/prepared-sha256.txt"
  printf '%s\n' "$task_label" > "$task_dir/prepared"
  echo 'owned M4 images prepared; no VM started'
  ;;
 --start|--start-firmware|--start-firmware-r2|--start-firmware-r3|--start-firmware-r4|--start-extra1-diagnosis|--start-extra1-final|--start-coexist-extra1)
  [ -d "$task_dir" ] && [ ! -L "$task_dir" ] && [ "$(stat -c '%u:%a' "$task_dir")" = 0:700 ] || exit 95
  [ "$(cat "$task_dir/owner")" = "$task_label" ] && [ "$(cat "$task_dir/prepared")" = "$task_label" ] || exit 96
  if alive "$task_dir/qemu.pid"; then echo 'owned M4 VM already running' >&2; exit 97; fi
  qs_base=base.qcow2
  qs_source=source.qcow2
  qs_nvme=nvme.qcow2
  qs_name=quickstart-m4-owned
  qs_dmi=QS-M4-ORIGINAL-20261130
  qs_smp=1
  case "$1" in
   --start-extra1-diagnosis|--start-extra1-final|--start-coexist-extra1)
    qs_phase=${1#--start-extra1-}
    if [ "$1" = --start-coexist-extra1 ]; then
     qs_phase=final
     qs_smp=2
    fi
    sha256sum -c "$task_dir/extra1-original-sha256.txt" >/dev/null || exit 99
    qs_base="base-extra1-$qs_phase.qcow2"
    qs_source="source-extra1-$qs_phase.qcow2"
    qs_nvme="nvme-extra1-$qs_phase.qcow2"
    qs_name="quickstart-m4-extra1-$qs_phase"
    qs_dmi=QS-M4-EXTRA1-DIAG-20261130
    [ "$qs_phase" != final ] || qs_dmi=QS-M4-EXTRA1-FINAL-20261130
    ;;
  esac
  if [ "$1" != --start ] && [ "$qs_dmi" = QS-M4-ORIGINAL-20261130 ]; then
   qs_suffix=
   case "$1" in --start-firmware-r2) qs_suffix=-r2;; --start-firmware-r3) qs_suffix=-r3;; --start-firmware-r4) qs_suffix=-r4;; esac
   qs_base="base-boot-preserved$qs_suffix.qcow2"
   qs_digest="firmware-image$qs_suffix.sha256"
   [ -f "$task_dir/$qs_digest" ] && [ ! -L "$task_dir/$qs_digest" ] || exit 98
   qs_expected=$(cat "$task_dir/$qs_digest")
   case "$qs_expected" in ''|*[!0-9a-f]*) exit 98;; esac
   [ "${#qs_expected}" = 64 ] || exit 98
   [ "$(sha256sum "$task_dir/$qs_base" | awk '{print $1}')" = "$qs_expected" ] || exit 98
  fi
  for qs_file in "$qs_base" "$qs_source" "$qs_nvme" vmlinuz; do [ -f "$task_dir/$qs_file" ] && [ ! -L "$task_dir/$qs_file" ] || exit 98; done
  qemu-system-x86_64 -enable-kvm -m 512 -smp "$qs_smp" -name "$qs_name" -smbios "type=1,serial=$qs_dmi" \
   -pidfile "$task_dir/qemu.pid" -kernel "$task_dir/vmlinuz" \
   -append 'root=PARTUUID=fe638594-e6b3-fa9f-3a56-4d4f9cfc0302 rootwait console=ttyS0,115200n8 noinitrd' \
   -drive "file=$task_dir/$qs_base,if=none,id=base,format=qcow2" \
   -device ide-hd,drive=base,bus=ide.0,unit=0,serial=QS-M4-BASE-20261130 \
   -drive "file=$task_dir/$qs_source,if=none,id=source,format=qcow2" \
   -device ide-hd,drive=source,bus=ide.0,unit=1,serial=QS-M4-SOURCE-20261130 \
   -drive "file=$task_dir/$qs_nvme,if=none,id=root-target,format=qcow2" \
   -device nvme,drive=root-target,serial=QS-M4-ROOT-20261130 \
   -netdev user,id=net0,restrict=on,hostfwd=tcp:127.0.0.1:23072-:22,hostfwd=tcp:127.0.0.1:23080-:80 \
   -device e1000,netdev=net0,mac=52:54:00:3d:0a:04 \
   -chardev "socket,id=serial,path=$task_dir/serial.sock,server=on,wait=off,logfile=$task_dir/serial$qs_base.log,logappend=on" \
   -serial chardev:serial -display none -monitor none -daemonize
  echo 'owned M4 VM started with private management forwards and restricted user network'
  ;;
 *) echo 'usage: storage-sandbox-lab-vm.sh --prepare | --start | --start-firmware[-r2|-r3|-r4] | --prepare-extra1 | --start-extra1-{diagnosis,final} | --start-coexist-extra1' >&2; exit 2;;
esac
