#!/bin/sh
# Temporary VM-only fixture setup. Never packaged into the product.
set -eu
test -f /etc/quickstart/storage/m05-3d0a-reboot.json
test -x /etc/quickstart/storage/m05-3d0a-tools/lvm-lab-reboot
set -C
cat > /etc/init.d/quickstart-m05-fixtures-3d0a <<'BOOT'
#!/bin/sh /etc/rc.common
START=09
start() {
  umask 077
  /etc/quickstart/storage/m05-3d0a-tools/lvm-lab-reboot restore-m05-boot > /etc/quickstart/storage/m05-3d0a-boot-restore.json 2> /etc/quickstart/storage/m05-3d0a-boot-restore.stderr
}
BOOT
chmod 0755 /etc/init.d/quickstart-m05-fixtures-3d0a
ln -s ../init.d/quickstart-m05-fixtures-3d0a /etc/rc.d/S09quickstart-m05-fixtures-3d0a
printf '%s\n' 'installed loop-only S09 fixture hook; native S11fstab/S15lvm2 unchanged'
