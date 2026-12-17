#!/bin/sh
set -eu
test -L /etc/rc.d/S09quickstart-m05-fixtures-3d0a
boot_fixture_link=$(readlink /etc/rc.d/S09quickstart-m05-fixtures-3d0a)
test "$boot_fixture_link" = ../init.d/quickstart-m05-fixtures-3d0a
test -f /etc/init.d/quickstart-m05-fixtures-3d0a
grep -Fq '/etc/quickstart/storage/m05-3d0a-tools/lvm-lab-reboot restore-m05-boot' /etc/init.d/quickstart-m05-fixtures-3d0a
rm /etc/rc.d/S09quickstart-m05-fixtures-3d0a
rm /etc/init.d/quickstart-m05-fixtures-3d0a
printf '%s\n' 'removed only the M05 temporary fixture hook; native services and test data retained'
