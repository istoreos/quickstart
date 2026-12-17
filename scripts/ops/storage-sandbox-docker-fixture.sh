#!/bin/sh
# Native Docker fixture preparation only in the owned final M4 COW guest.
set -eu
[ "$(cat /proc/sys/kernel/random/boot_id)" = 67b4a852-94a5-4fae-bf13-b590b9a18e4b ]
[ "$(cat /sys/class/dmi/id/product_serial)" = QS-M4-EXTRA1-FINAL-20261130 ]
[ "$(sed 's/[[:space:]]*$//' /sys/class/block/nvme0n1/device/serial)" = QS-M4-ROOT-20261130 ]
state=/overlay/upper/etc/quickstart/sandbox/root.json
[ "$(jsonfilter -i "$state" -e '@.taskId')" = 537781d591d6d3ad997025fa33394de99ca73c0766e152843feb7fcbd9b9efaf ]
[ "$(jsonfilter -i "$state" -e '@.phase')" = active ]
# This exact boot's peer kernel node was read back by the lifecycle gate.
# OpenWrt's no-argument block scan omits DM nodes on this image.
block info /dev/dm-5 | grep -F 'UUID="3b49616a-1c7b-4258-b919-1fd57477c826"' | grep -F 'MOUNT="/mnt/m4c-data"' | grep -F 'TYPE="ext4"' >/dev/null
[ "$(sha256sum /etc/config/dockerd | cut -d' ' -f1)" = 6588c5ee862598a36ab6f36a04a05adc0fe4d311da123a14e5bdc2c534966e0b ]
[ "$(sha256sum /etc/init.d/dockerd | cut -d' ' -f1)" = 385e9f9ad76bcdec7ddfcf9462020124d101b8e763e77ac6c09bccdd78883f89 ]
[ "$(sha256sum /tmp/qs-m4c-container-rootfs.tar | cut -d' ' -f1)" = b8fe21e24494e9808682c95b349eace88f5f89080045c4a33ba82048be644edc ]
! pidof dockerd >/dev/null
[ ! -e /mnt/m4c-data/docker ]
owned=/etc/quickstart/storage/m4c-native-docker-fixture
[ ! -e "$owned" ]
umask 077
mkdir "$owned"
printf '%s\n' quickstart-m4c-native-docker-20261130 > "$owned/owner"
cp /etc/config/dockerd "$owned/dockerd.before"
sha256sum /etc/config/dockerd /etc/init.d/dockerd
# Fixture setup uses native configuration. Existing QS handoff records stay
# untouched, including their unavailable old Loop target. No init hook is added.
uci set dockerd.globals.data_root=/mnt/m4c-data/docker
uci commit dockerd
/etc/init.d/dockerd enable
/etc/init.d/dockerd start
attempt=0
until docker info --format '{{.DockerRootDir}}' > "$owned/runtime-path" 2>/dev/null; do
    attempt=$((attempt+1))
    [ "$attempt" -lt 30 ]
    sleep 1
done
[ "$(cat "$owned/runtime-path")" = /mnt/m4c-data/docker ]
docker import --change 'ENTRYPOINT ["/qs-fixture"]' /tmp/qs-m4c-container-rootfs.tar quickstart-m4c-native:20261130
docker create --name qs-m4c-continuous --network none --restart always \
    --env QS_M3_FIXTURE=owned-test-container --env QS_M4_KEEP_RUNNING=owned-test-container quickstart-m4c-native:20261130
docker start qs-m4c-continuous
docker inspect --format '{{.Id}}|{{.Image}}|{{.State.Running}}|{{.GraphDriver.Data.UpperDir}}|{{.HostConfig.RestartPolicy.Name}}' qs-m4c-continuous
docker logs --tail 2 qs-m4c-continuous
sha256sum /etc/config/dockerd /etc/init.d/dockerd "$state"
