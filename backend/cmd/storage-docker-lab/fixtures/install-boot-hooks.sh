#!/bin/sh
# VM-only enrolled-loop and failure fixtures; never packaged into the product.
set -eu
test -x /etc/quickstart/storage/m06-3d0a-tools/quickstart-storage-docker-lab
test -f /etc/quickstart/storage/m05-3d0a-reboot.json
set -C
cat > /etc/init.d/quickstart-m06-loops-3d0a <<'BOOT'
#!/bin/sh /etc/rc.common
START=09
start() {
  umask 077
  /etc/quickstart/storage/m06-3d0a-tools/quickstart-storage-docker-lab restore-boot-loops > /etc/quickstart/storage/m06-3d0a-tools/restore.stdout 2> /etc/quickstart/storage/m06-3d0a-tools/restore.stderr
}
BOOT
cat > /etc/init.d/quickstart-m06-inject-3d0a <<'BOOT'
#!/bin/sh /etc/rc.common
START=98
start() {
  umask 077
  /etc/quickstart/storage/m06-3d0a-tools/quickstart-storage-docker-lab boot-inject > /etc/quickstart/storage/m06-3d0a-tools/inject.stdout 2> /etc/quickstart/storage/m06-3d0a-tools/inject.stderr
}
BOOT
chmod 0755 /etc/init.d/quickstart-m06-loops-3d0a /etc/init.d/quickstart-m06-inject-3d0a
ln -s ../init.d/quickstart-m06-loops-3d0a /etc/rc.d/S09quickstart-m06-loops-3d0a
ln -s ../init.d/quickstart-m06-inject-3d0a /etc/rc.d/S98quickstart-m06-inject-3d0a
