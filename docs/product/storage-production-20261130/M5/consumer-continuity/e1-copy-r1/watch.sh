set -eu
trap 'exit 125' HUP INT TERM
test "$(cat /sys/class/dmi/id/product_serial)" = QS-M5-ROOTQUAL-20261203
test "$(cat /proc/sys/kernel/random/boot_id)" = 01c83dea-0521-46ea-bbff-b1eb1a119f45
i=0
while test "$i" -lt 12000 && test ! -e /tmp/qs-e1-copy-r1/stop; do
 if test -s /mnt/volume-42248b0c49fff99ee5db9ea1/docker/qs-e1-copy/000.bin && test ! -e /mnt/volume-42248b0c49fff99ee5db9ea1/docker/qs-e1-copy/127.bin; then
  for pid in $(pidof rsync || true); do
   test -e /proc/$pid/stat || continue
   test "$(readlink /proc/$pid/exe)" = /usr/bin/rsync || continue
   args=$(tr '\000' ' ' < /proc/$pid/cmdline)
   case "$args" in *--dry-run*|*--server*) continue;; esac
   case "$args" in *--checksum*) :;; *) continue;; esac
   parent=$(awk '{print $4}' /proc/$pid/stat)
   test -e /proc/$parent/cmdline || continue
   args=$(tr '\000' ' ' < /proc/$parent/cmdline)
   case "$args" in *quickstart-docker-copy*) :;; *) continue;; esac
   test "$(readlink /proc/$parent/fd/3)" = /mnt/volume-6513cebd3d85c19d51854618/docker || continue
   test "$(readlink /proc/$parent/fd/4)" = /mnt/volume-42248b0c49fff99ee5db9ea1/docker || continue
   start=$(awk '{print $22}' /proc/$pid/stat)
   test ! -e /tmp/qs-e1-copy-r1/stop || exit 124
   test "$(cat /proc/sys/kernel/random/boot_id)" = 01c83dea-0521-46ea-bbff-b1eb1a119f45
   kill -STOP "$pid"
   test "$(awk '{print $22}' /proc/$pid/stat)" = "$start"
   kill -KILL "$pid"
   printf '{"signal":"SIGKILL","pid":%s,"parentPid":%s,"startTicks":%s,"firstLeafPresent":true,"lastLeafAbsent":true}\n' "$pid" "$parent" "$start"
   exit 0
  done
 fi
 i=$((i+1))
 sleep 0.02
done
exit 124
