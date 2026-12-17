#!/bin/sh
# Copyright (C) 2010 OpenWrt.org
# Copyright (C) 2020-2023 jjm2473@gmail.com

DEFAULT_OVERLAY_FS="ext4"
OVERLAY_LABEL="etc"

OVERLAY_FS=${DEFAULT_OVERLAY_FS}
OVERLAY_DEV=

log() {
	echo "<1>mount_root: $1" >/dev/kmsg
}

inlog() {
	$@ >/dev/kmsg 2>&1
}

. /lib/functions/istoreos-boot.sh

validate_overlay_partition()
{
	log "- mount overlayfs -"

	# Check device existence
	[ ! -e "$OVERLAY_DEV" ] && \
		log "overlay: $OVERLAY_DEV not found" && return 1

	[ -n "$FSTYPE" ] && return 0

	# get filesystem
	if dd if="$OVERLAY_DEV" bs=5 count=1 2>/dev/null | grep -qF RESET; then
		FSTYPE=RESET
		log "overlay: $OVERLAY_DEV marked as RESET, format later"
		return 0
	elif blkid -o device -t LABEL=$OVERLAY_LABEL "$OVERLAY_DEV" >/dev/null; then
		FSTYPE=`blkid -o value -s TYPE $OVERLAY_DEV`
	else
		FSTYPE=RESET
		log "overlay: $OVERLAY_DEV not labeled, format later"
		return 0
	fi

	if [ -z "$FSTYPE" ]; then
		log "overlay: no valid filesystem"
	else
		log "overlay: filesystem $FSTYPE found"
	fi
}

format_overlay_partition()
{
	local RET
	[ "$FSTYPE" = "$OVERLAY_FS" ] && return 0

	log "overlay: try to format $OVERLAY_DEV as $OVERLAY_FS partition"

	case "$OVERLAY_FS" in
		ext4)
			mkfs.ext4 -q -j -FF -L $OVERLAY_LABEL "$OVERLAY_DEV"
			RET=$?
			[ $RET -ne 0 ] || tune2fs -o '^user_xattr,^acl' -r 1024 "$OVERLAY_DEV"
			;;
		*)
			log "overlay: unhandled fs type : $OVERLAY_FS"
			RET=1
			;;
	esac

	if [ $RET -ne 0 ]; then
		log "overlay: format command failed ret: $RET"
	else
		echo 3 > /proc/sys/vm/drop_caches
		FSTYPE=$OVERLAY_FS
	fi

	return $RET
}

check_overlay_partition()
{
	case "$FSTYPE" in
		ext4)
			fsck.ext4 -y "$OVERLAY_DEV" >/dev/null
			sync
			resize2fs "$OVERLAY_DEV"
			sync
			;;
	esac
}

mount_overlay_partition()
{
	local RET
	mount -t $OVERLAY_FS "$OVERLAY_DEV" /overlay
	RET=$?

	[ $RET -ne 0 ] && \
		log "overlay: failed to mount $OVERLAY_DEV as $OVERLAY_FS partition ret: $RET" && return $RET

	log 'overlay: successfully mounted'
}

OVERLAYFS_XATTR=""
is_overlayfs_use_xattr() {
	# only linux 4.13 or above
	[ -z "$OVERLAYFS_XATTR" ] && OVERLAYFS_XATTR=$([ "0$((`uname -r | cut -d. -f1-2 | sed 's/\./ * 100 + /'`))" -ge 413 ] && echo 1 || echo 0)
	[ "$OVERLAYFS_XATTR" = "1" ]
}

ROOTFS_UUID=""
rootfs_uuid() {
	if [ -z "$ROOTFS_UUID" ]; then
		ROOTFS_UUID=`block info | grep -Fw 'MOUNT="/"' | sed -E 's/.* UUID="([^"]+)" .*/\1/'`
		[ -z "$ROOTFS_UUID" ] && ROOTFS_UUID="UNKNOWN"
	fi
	echo "$ROOTFS_UUID"
}

update_overlay_lower_uuid() {
	local realuuid=`rootfs_uuid`
	local lastuuid="NULL"
	if [ -f "$1/.rootfs-uuid" ]; then
		lastuuid=`cat "$1/.rootfs-uuid"`
	fi
	if [ "$realuuid" != "$lastuuid" ]; then
		echo "$realuuid" >"$1/.rootfs-uuid"
		return 0
	fi
	return 1
}

clean_overlayfs_origin() {
	local line
	cd "$1"
	getfattr -R -P -h --match='trusted.overlay.origin' . 2>/dev/null | grep '^# file: ' | cut -c9- | while read; do
		line="$REPLY"
		setfattr -x "trusted.overlay.origin" -h "$line" 2>/dev/null
	done
	cd - >/dev/null 2>&1
}

clean_overlayfs_redundant_opaque() {
	local line
	cd "$1"
	getfattr -R -P -h --match='trusted.overlay.opaque' . 2>/dev/null | grep '^# file: ' | cut -c9- | while read; do
		line="$REPLY"
		[ -z "$line" -o -d "/$line" ] && continue
		setfattr -x "trusted.overlay.opaque" -h "$line" 2>/dev/null
	done
	cd - >/dev/null 2>&1
}

clean_overlayfs_redundant_whiteout_marker()
{
	local line
	cd "$1"
	find upper -xdev -path 'upper/opt' -prune ! -type d -o -type c -perm 0 -user 0 -group 0 | sed 's#^upper/#/#g' | while read; do
		line="$REPLY"
		[ ! -e "$line" -a \( -z "$2" -o ! -e "$2/upper$line" \) ] && \
			rm -f "upper$line"
	done
	cd - >/dev/null 2>&1
}

clean_overlayfs_redundant_whiteout_marker_luci()
{
	local line
	[ -d "$1/upper/usr/lib/lua/luci" ] || return 0
	cd "$1/upper/usr/lib/lua"
	find luci -xdev -type c -perm 0 -user 0 -group 0 | while read; do
		line="$REPLY"
		[ ! -e "/usr/lib/lua/$line" -a \( -z "$2" -o ! -e "$2/upper/usr/lib/lua/$line" \) ] && \
			rm -f "$line"
	done
	cd - >/dev/null 2>&1
}

clean_os_version_files()
{
	cd "$1"
	rm -f upper/etc/openwrt_release \
		upper/etc/openwrt_version \
		upper/usr/lib/os-release
	cd - >/dev/null 2>&1
}

nonconf_files_of_pkg() {
	local pkgname="$1"
	if [ -s /usr/lib/opkg/info/${pkgname}.conffiles ]; then
		grep -hvxFf /usr/lib/opkg/info/${pkgname}.conffiles \
			/usr/lib/opkg/info/${pkgname}.list
	else
		cat /usr/lib/opkg/info/${pkgname}.list
	fi
}

clean_pkg_content() {
	local overlay="$1"
	local pkgname="$2"
	local line

	if [ -f /usr/lib/opkg/info/${pkgname}.control ]; then
		if [ -f /usr/lib/opkg/info/${pkgname}.list ]; then
			nonconf_files_of_pkg "${pkgname}" | grep -v '^/etc/uci-defaults/' | while read; do
				line="$REPLY"
				rm -f "$overlay/upper/${line}"
			done
			rm -f $overlay/upper/usr/lib/opkg/info/${pkgname}.list
		fi
		rm -f $overlay/upper/usr/lib/opkg/info/${pkgname}.*
	fi
}

pkg_depends_rec() {
	local pkgname="$1"
	local line
	local dep
	local deps

	echo "${pkgname}" | grep -q '^kmod-' && return

	if [ -f /usr/lib/opkg/info/${pkgname}.control -a ! -f /tmp/reset_core_packages/${pkgname} ]; then
		deps=`grep '^Depends: ' /usr/lib/opkg/info/${pkgname}.control | sed -e 's/^Depends: //' -e 's/ ([^)]*)//g' -e 's/,/ /g'`
		touch /tmp/reset_core_packages/${pkgname}
		for dep in $deps ; do
			pkg_depends_rec "$dep"
		done
	fi
}

list_core_packages()
{
	local pkg
	mkdir -p /tmp/reset_core_packages
	for pkg in \
		luci-compat luci-lua-runtime luci-lib-base luci-base uhttpd luci-ssl-openssl luci-ssl \
		rpcd procd \
		netifd dnsmasq-full dnsmasq firewall4 \
		block-mount \
		curl \
		ttyd dropbear kernel
	do
		pkg_depends_rec $pkg
	done
}

reset_core_packages()
{
	local overlay="$1"
	local running_ver=$(grep 'DISTRIB_RELEASE=' /etc/openwrt_release 2>/dev/null | sed -E "s/.*='(.+)'.*/\1/")
	[ "v$(cat "$overlay/.upgrading" 2>/dev/null)" = "v$running_ver" ] && return
	local pkg
	[ -d /tmp/reset_core_packages ] || list_core_packages
	echo "Reset packages in $overlay: `ls /tmp/reset_core_packages/ | xargs echo`" | dd bs=960 2>/dev/null
	ls /tmp/reset_core_packages/ | while read; do
		pkg="$REPLY"
		clean_pkg_content "$overlay" $pkg
	done
}

clean_kmods()
{
	local DUMMY_VERSION=0.0.0-r1
	if [ -d "$1/upper/usr/lib/opkg/info" ]; then
		local compat=`grep -m1 '^Version: ' /usr/lib/opkg/info/kernel.control | sed 's/^Version: //'`
		if [ -n "$compat" ]; then
			cd "$1/upper/usr/lib/opkg/info"
			# ignore processed
			grep -Lm1 '^Version: '$DUMMY_VERSION'$' kmod-*.control 2>/dev/null | sed 's/.control$//' > /tmp/cand_kmods.txt

			if [ -s /tmp/cand_kmods.txt ]; then
				grep -LFm1 "kernel (=$compat)" kmod-*.control | sed 's/.control$//' | grep -Fxf /tmp/cand_kmods.txt > /tmp/del_kmods.txt
				grep -lFm1 "kernel (=$compat)" kmod-*.control | sed 's/.control$//' | grep -Fxf /tmp/cand_kmods.txt > /tmp/safe_kmods.txt
			else
				> /tmp/del_kmods.txt
			fi
			rm -f /tmp/cand_kmods.txt

			# remove duplicated
			if [ -s /tmp/safe_kmods.txt ]; then
				( cd /usr/lib/opkg/info && ls kmod-*.control 2>/dev/null | sed 's/.control$//' ) | grep -Fxf /tmp/safe_kmods.txt >> /tmp/del_kmods.txt
			fi
			rm -f /tmp/safe_kmods.txt

			if [ -s /tmp/del_kmods.txt ]; then
				echo "Clean kmods in $1: `cat /tmp/del_kmods.txt | xargs echo`" | dd bs=960 2>/dev/null

				cat /tmp/del_kmods.txt | sed 's/$/.list/' | xargs cat | sed "s#^/#$1/upper/#" | xargs -r rm -f
				cat /tmp/del_kmods.txt | xargs -rn1 sh -c 'rm -f $0.list $0.prerm $0.postinst'
				cat /tmp/del_kmods.txt | sed 's/$/.control/' | xargs -r sed -i 's/^Version: .*$/Version: '$DUMMY_VERSION'/g'
			fi
			rm -f /tmp/del_kmods.txt
			cd - >/dev/null 2>&1
			return 0
		fi
	else
		return 0
	fi

	# rm -rf $1/upper/lib/modules $1/upper/etc/modules-boot.d \
	# 	$1/upper/etc/modules.d $1/upper/usr/lib/opkg/info/kmod-* \
	# 	$1/upper/usr/lib/opkg/info/kernel.* 2>/dev/null
}

prepare_primary_overlay()
{
	if [ -f /overlay/.reset ]; then
		rm -rf /overlay/upper /overlay/work
		rm -f /overlay/.reset
		sync /overlay
	fi
}

prepare_primary_overlay_after_merge()
{
	if [ -d /overlay/upper ]; then
		if update_overlay_lower_uuid /overlay || [ -f /overlay/.upgrading ] ; then
			clean_os_version_files /overlay
			reset_core_packages /overlay
			touch /overlay/.upgrading
		fi
		if [ -f /overlay/.upgrading -o -f /overlay/.merged ] ; then
			if is_overlayfs_use_xattr ; then
				clean_overlayfs_origin /overlay/upper
				clean_overlayfs_redundant_opaque /overlay/upper
			fi
			clean_overlayfs_redundant_whiteout_marker /overlay
		else
			clean_overlayfs_redundant_whiteout_marker_luci /overlay
		fi
	else
		update_overlay_lower_uuid /overlay
	fi
	if [ -f /overlay/upper/usr/lib/opkg/.upgrading ]; then
		clean_kmods /overlay
	fi

	rm -f /overlay/.upgrading /overlay/.merged

	mkdir -p /overlay/upper /overlay/work
}

pivot_root_to_overlayfs()
{
	# pivot
	mount --move /proc /mnt/proc

	pivot_root /mnt /mnt/rom || return 1

	mount --move /rom/dev /dev
	mount --move /rom/tmp /tmp
	mount --move /rom/sys /sys
	mount --move /rom/overlay /overlay
}

# TEST FIRMWARE ONLY. The immutable seven-file manifest binds this wrapper.
# Kill only its own guard child, in a new fenced VM, after actual partial effect.
qs_interrupt_commit_fixture()
{
    local control=/overlay/upper/etc/quickstart/storage
    local fixture=$control/qs-commit-fault-fixture
    local intent=$control/root-maintenance.json
    local stage=/tmp/extroot/overlay
    if [ ! -e "$fixture" ]; then
        /usr/libexec/quickstart-storage-guard root-sandbox-prepare
        return $?
    fi
    [ "$(cat /sys/class/dmi/id/product_serial)" = QS-M4-COMMIT-20261201 ] || return 1
    [ "$(cat /sys/class/block/nvme0n1/device/serial)" = "QS-M4-COMMIT-ROOT   " ] || return 1
    [ ! -L "$fixture" ] && [ "$(stat -c '%a:%u' "$fixture")" = 600:0 ] || return 1
    local before_boot commit_task root_dm_uuid mode
    {
        IFS= read -r before_boot
        IFS= read -r commit_task
        IFS= read -r root_dm_uuid
        IFS= read -r mode
    } < "$fixture"
    [ ${#before_boot} -eq 36 ] && [ ${#commit_task} -eq 64 ] && [ ${#root_dm_uuid} -eq 68 ] || return 1
    case "$before_boot:$commit_task" in *[!a-f0-9:-]*) return 1;; esac
    case "$root_dm_uuid" in LVM-*[!A-Za-z0-9-]*|'') return 1;; LVM-*) ;; *) return 1;; esac
    case "$mode" in base|clear) ;; *) return 1;; esac
    local boot="$(cat /proc/sys/kernel/random/boot_id)"
    [ "$boot" != "$before_boot" ] || return 1
    grep -Eq '"taskId"[[:space:]]*:[[:space:]]*"'"$commit_task"'"' "$intent" || return 1
    grep -Eq '"action"[[:space:]]*:[[:space:]]*"commit"' "$intent" || return 1
    # A later ordinary boot invokes only the unchanged no-replay decision.
    if ! grep -Eq '"phase"[[:space:]]*:[[:space:]]*"requested"' "$intent"; then
        /usr/libexec/quickstart-storage-guard root-sandbox-prepare
        return $?
    fi
    [ ! -e "$control/qs-commit-fault-intent.json" ] && [ ! -e "$control/qs-commit-fault-kill.txt" ] || return 1
    /usr/libexec/quickstart-storage-guard root-sandbox-prepare &
    local guard_pid=$!
    local attempt=0 phase changed present n leaf number current_fs
    while [ "$attempt" -lt 2400 ] && kill -0 "$guard_pid" 2>/dev/null; do
        attempt=$((attempt + 1))
        phase=writing
        [ "$mode" = base ] || phase=clearing
        changed=; present=
        if grep -Eq '"phase"[[:space:]]*:[[:space:]]*"'"$phase"'"' "$intent"; then
            if [ "$mode" = base ]; then
                if [ "$(cat /overlay/upper/000-qs-commit-fault-000000 2>/dev/null)" = qs-commit-base-new ] && [ "$(cat /overlay/upper/000-qs-commit-fault-000511 2>/dev/null)" = qs-commit-base-old ]; then
                    changed=000-qs-commit-fault-000000
                    present=000-qs-commit-fault-000511
                fi
            else
                n=0
                while [ "$n" -lt 4096 ]; do
                    leaf="$(printf 'f%06d' "$n")"
                    if [ -e "$stage/upper/root/qs-commit-partial-files/$leaf" ]; then present=$leaf; else changed=$leaf; fi
                    n=$((n + 64))
                done
            fi
            if [ -n "$present" ] && [ -n "$changed" ]; then
                kill -STOP "$guard_pid" || return 1
                number="$(awk '$5=="/tmp/extroot/overlay" { print $3 }' /proc/self/mountinfo)"
                current_fs="$(stat -f -c %t /)"
                case "$number" in ''|*[!0-9:]*) kill -CONT "$guard_pid"; wait "$guard_pid"; return $?;; esac
                if [ "$current_fs" != 73717368 ] || [ "$(cat /sys/dev/block/"$number"/dm/uuid)" != "$root_dm_uuid" ] || ! grep -Eq '"phase"[[:space:]]*:[[:space:]]*"'"$phase"'"' "$intent"; then
                    kill -CONT "$guard_pid"
                    wait "$guard_pid"
                    return $?
                fi
                if [ "$mode" = base ]; then
                    [ "$(cat /overlay/upper/"$changed")" = qs-commit-base-new ] && [ "$(cat /overlay/upper/"$present")" = qs-commit-base-old ] || { kill -CONT "$guard_pid"; wait "$guard_pid"; return $?; }
                else
                    grep -q '"resultBase"' "$intent" && [ -e "$stage/upper/root/qs-commit-partial-files/$present" ] && [ ! -e "$stage/upper/root/qs-commit-partial-files/$changed" ] || { kill -CONT "$guard_pid"; wait "$guard_pid"; return $?; }
                fi
                (
                    umask 077
                    set -C
                    cat "$intent" > "$control/qs-commit-fault-intent.json"
                    printf '%s\n%s\n%s\n%s\n%s\n%s\n%s\n%s\n' "$boot" "$commit_task" "$mode" "$root_dm_uuid" "$number" "$phase" "$changed" "$present" > "$control/qs-commit-fault-kill.txt"
                ) || { kill -CONT "$guard_pid"; wait "$guard_pid"; return $?; }
                sync
                kill -KILL "$guard_pid" || return 1
                wait "$guard_pid" 2>/dev/null || true
                # Unmount the already-existing stage normally. Never mount,
                # repair or activate the retained partial root afterwards.
                umount "$stage" || return 1
                echo "QS-COMMIT-FAULT: production guard killed after durable $phase and actual partial $mode effect" >&2
                return 1
            fi
        fi
        sleep 0.05
    done
    # A missed injection is a failed test, never permission for a late kill.
    wait "$guard_pid"
    return $?
}

mount_extroot()
{
	# Managed root selection precedes the legacy extroot configuration.
	qs_interrupt_commit_fixture
	local qs_ret=$?
	case "$qs_ret" in
		0) QS_ROOT_SANDBOX=1; return 0 ;;
		10) ;; # No managed association: retain native legacy behavior.
		*) QS_ROOT_SANDBOX_FAILED=1; log 'managed sandbox not prepared; use base without replaying legacy extroot'; return 1 ;;
	esac
	[ -f /overlay/upper/etc/config/fstab ] || return 1
	# let `block extroot` read /overlay/upper/etc/config/fstab
	mount --bind /overlay/upper/etc/config /etc/config || return 1
	block extroot
	local ret=$?
	umount /etc/config
	return $ret
}

apply_overlayfs_opaque() {
	local line
	local dest="$2"
	cd "$1"
	if is_overlayfs_use_xattr; then
		getfattr -R -P -h --match='trusted.overlay.opaque' upper 2>/dev/null | grep '^# file: ' | cut -c9- | while read; do
			line="$REPLY"
			rm -rf "$dest/$line"
		done
	fi
	find upper -xdev -type c | while read; do
		line="$REPLY"
		rm -rf "$dest/$line"
	done
	cd - >/dev/null 2>&1
}

prepare_ext_overlay()
{
	local newoverlaydir=$1
	local overlaydir=$2

	# Managed roots never consume legacy reset/commit/upgrading markers.
	# The guard has already checked the private volume marker and directories.
	if [ "$QS_ROOT_SANDBOX" = 1 ]; then
		prepare_primary_overlay_after_merge
		touch "$overlaydir/.clean"
		return 0
	fi

	if [ -f "$newoverlaydir/.reset" ]; then
		rm -rf "$newoverlaydir/upper"
		rm -f "$newoverlaydir/.commit" "$newoverlaydir/.reset"
	elif [ -f "$newoverlaydir/.commit" ]; then
		if [ -d "$newoverlaydir/upper" ]; then
			apply_overlayfs_opaque "$newoverlaydir" "$overlaydir"
		fi
		cp -a "$newoverlaydir/upper/." "$overlaydir/upper" && {
			touch "$overlaydir/.merged"
			rmdir "$overlaydir/upper/ext_overlay"
			rm -rf "$newoverlaydir/upper"
			mkdir -m 0755 -p "$newoverlaydir/upper/ext_overlay"
		}
		rm -f "$newoverlaydir/.commit"
	else
		prepare_primary_overlay_after_merge
		touch "$overlaydir/.clean"
		if [ -f "$newoverlaydir/upper/usr/lib/opkg/.upgrading" ]; then
			clean_kmods "$newoverlaydir"
		fi
		if [ -f "$newoverlaydir/.upgrading" ]; then
			clean_os_version_files "$newoverlaydir"
			reset_core_packages "$newoverlaydir"
			is_overlayfs_use_xattr && clean_overlayfs_origin "$newoverlaydir/upper"
		fi
		if [ -d "$newoverlaydir/upper" -a \( -f "$newoverlaydir/upper/usr/lib/opkg/.upgrading" -o ! -f "$overlaydir/.sandbox" \) ]; then
			clean_overlayfs_redundant_whiteout_marker "$newoverlaydir" "$overlaydir"
		else
			clean_overlayfs_redundant_whiteout_marker_luci "$newoverlaydir" "$overlaydir"
		fi
	fi

	rm -f "$newoverlaydir/.upgrading"

	( mkdir -m 0755 -p $newoverlaydir/upper/ext_overlay && \
		  mkdir -m 0755 -p $newoverlaydir/work ) || return 1

	return 0
}

prepare_mnt()
{
	rm -rf /tmp/reset_core_packages
	prepare_primary_overlay

	if mount_extroot && mountpoint -q /tmp/extroot/mnt; then
		local dir
		for dir in proc dev tmp sys overlay rom root; do
			mkdir -m 0755 /tmp/extroot/mnt/$dir
		done
		if mount --move /tmp/extroot/mnt /mnt; then
			# writeable extroot existed, we don't need overlay
			umount /tmp/extroot/overlay
			return 0
		fi
		umount /tmp/extroot/mnt
	fi

	local lowerdir=/
	local overlaydir=/overlay

	if [ "$QS_ROOT_SANDBOX_FAILED" != 1 ] && mountpoint -q /tmp/extroot/overlay; then
		# use ext overlay as upper layer
		local newoverlaydir=/tmp/extroot/overlay
		if [ `mountpoint -x "$OVERLAY_DEV"` != `mountpoint -d $newoverlaydir` ] && \
		  prepare_ext_overlay $newoverlaydir $overlaydir && \
		  mount --move /tmp/extroot/overlay /ext_overlay; then
			lowerdir=$overlaydir/upper:$lowerdir
			overlaydir=/ext_overlay
		else
			umount /tmp/extroot/overlay
		fi
	fi
	if [ -f /overlay/.clean ]; then
		rm -f /overlay/.clean
	else
		prepare_primary_overlay_after_merge
	fi

	rm -rf /tmp/reset_core_packages

	mount -o noatime,index=off,nfs_export=off,metacopy=off,redirect_dir=nofollow,lowerdir=$lowerdir,upperdir=$overlaydir/upper,workdir=$overlaydir/work \
		-t overlay "overlayfs:/overlay" /mnt \
		|| return 1

	if [ "$QS_ROOT_SANDBOX" = 1 ]; then
		if [ "$overlaydir" != /ext_overlay ] || ! /usr/libexec/quickstart-storage-guard root-sandbox-bind; then
			# Normal unmount only. Do not continue on an unverified managed root.
			mountpoint -q /mnt/etc/quickstart/storage && umount /mnt/etc/quickstart/storage
			umount /mnt || return 1
			mountpoint -q /ext_overlay && { umount /ext_overlay || return 1; }
			QS_ROOT_SANDBOX=
			overlaydir=/overlay
			mount -o noatime,index=off,nfs_export=off,metacopy=off,redirect_dir=nofollow,lowerdir=/,upperdir=/overlay/upper,workdir=/overlay/work -t overlay 'overlayfs:/overlay' /mnt || return 1
		fi
	fi

	if [ "$overlaydir" = "/ext_overlay" ]; then
		[ -f "/overlay/.sandbox" ] || touch "/overlay/.sandbox"
	else
		rm -f "/overlay/.sandbox"
	fi

	sync

	return 0
}

post_extroot()
{
	mountpoint -q /rom/ext_overlay && mount --move /rom/ext_overlay /ext_overlay
	mountpoint -q /tmp/extroot/overlay && umount /tmp/extroot/overlay
	rmdir /tmp/extroot/overlay
	mountpoint -q /tmp/extroot/mnt && umount /tmp/extroot/mnt
	rmdir /tmp/extroot/mnt
	rmdir /tmp/extroot
	mountpoint -q /rom/dev && umount /rom/dev
}

do_mount_overlayfs()
{
	[ ! -e /rom/note ] && return 0

	inlog get_overlay_partition || return 1

	inlog validate_overlay_partition || return 1

	inlog format_overlay_partition || return 1

	inlog check_overlay_partition

	inlog mount_overlay_partition || return 1

	# if we are in recovery mode, just skip pivot_root
	if [ -f /.recovery_mode ]; then
		rm -f /rom/note >/dev/null 2>&1
		return 0
	fi

	inlog prepare_mnt || return 1

	inlog pivot_root_to_overlayfs || return 1

	post_extroot >/dev/null 2>&1

	if [ "$QS_ROOT_SANDBOX" = 1 ]; then
		# Immutable owner after pivot; a failed observation is never success.
		inlog /rom/usr/libexec/quickstart-storage-guard root-sandbox-verify || log 'managed sandbox boot remains unverified'
	fi

	inlog mount --make-shared -t tmpfs -o size=4M tmpfs /mnt

	return 0
}

[ -n "$1" -a "$1" != "start" ] || ( do_mount_overlayfs && exit 0 )
