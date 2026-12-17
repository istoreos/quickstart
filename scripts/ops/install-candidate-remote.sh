#!/bin/sh
set -eu

# This script runs on the OpenWrt target. Keep it dependency-light and pass
# every deployment-specific value as a positional argument.
[ "$#" -eq 16 ] || [ "$#" -eq 18 ] || [ "$#" -eq 19 ] || [ "$#" -eq 23 ] || {
    echo "usage: $0 RELEASE_ID BINARY_TMP WEB_ZIP_TMP BINARY WEB_DIR TEMPLATE BACKUP_ROOT SERVICE BINARY_SHA INDEX_SHA EN_SHA ASSET_VERSION HEALTH_URL STAGE_ROOT HEALTH_ATTEMPTS CONFIG_ROOT [STYLE_SHA VENDOR_SHA [WEB_ONLY [GUARD_TMP HOOK_TMP GUARD_SHA HOOK_SHA]]]" >&2
    exit 2
}

release_id="$1"
binary_tmp="$2"
web_zip_tmp="$3"
remote_binary="$4"
remote_web_dir="$5"
remote_template="$6"
backup_root="$7"
remote_service="$8"
expected_binary_sha="$9"
shift 9
expected_index_sha="$1"
expected_en_sha="$2"
asset_version="$3"
health_url="$4"
stage_root="$5"
health_attempts="$6"
config_root="$7"
keep_path="${config_root%/}/lib/upgrade/keep.d/quickstart-state"
expected_style_sha="${8:-}"
expected_vendor_sha="${9:-}"
web_only="${10:-0}"
guard_tmp="${11:-}"
hook_tmp="${12:-}"
expected_guard_sha="${13:-}"
expected_hook_sha="${14:-}"
guard_path="${config_root%/}/usr/libexec/quickstart-storage-guard"
hook_path="${config_root%/}/etc/hotplug.d/block/10-mount"
paired_guard=0
if [ -n "$guard_tmp$hook_tmp$expected_guard_sha$expected_hook_sha" ]; then
    [ "$web_only" = 0 ] && [ -n "$guard_tmp" ] && [ -n "$hook_tmp" ] && [ -n "$expected_guard_sha" ] && [ -n "$expected_hook_sha" ] || exit 2
    paired_guard=1
fi
case "$web_only" in 0|1) ;; *) echo "invalid web-only mode" >&2; exit 2 ;; esac

case "$release_id:$asset_version" in
    *[!A-Za-z0-9._:-]*) echo "invalid release or asset version" >&2; exit 2 ;;
esac

backup_dir="${backup_root}/${release_id}"
stage_dir="${stage_root}/${release_id}"
stage_web="${stage_dir}/luci-static/quickstart"
next_web="${remote_web_dir}.quickstart-next"
previous_web="${remote_web_dir}.quickstart-previous"
template_next="${remote_template}.quickstart-next"
rollback_active=0
install_complete=0

health_probe() {
    probe_url="$1"
    case "$probe_url" in unix:*)
        # HTTP listener is private and authenticated. Its exact unauthenticated
        # denial proves the assembled API is serving without creating a root
        # session during deployment; live authorized checks run afterwards.
        curl -fsS --max-time 3 --unix-socket "${probe_url#unix:}" \
            http://localhost/cgi-bin/luci/istore/system/version/ | grep -Fxq '{"error":"Forbidden","success":-1001}'
        return $?
    ;; esac
    if command -v curl >/dev/null 2>&1; then
        curl -fsS --max-time 3 -H 'X-Forwarded-Sid: deploy-smoke' "$probe_url" >/dev/null 2>&1
    elif command -v uclient-fetch >/dev/null 2>&1; then
        uclient-fetch --quiet --timeout=3 --header='X-Forwarded-Sid: deploy-smoke' -O /dev/null "$probe_url" >/dev/null 2>&1
    elif command -v wget >/dev/null 2>&1; then
        wget -q -T 3 -O /dev/null --header='X-Forwarded-Sid: deploy-smoke' "$probe_url" >/dev/null 2>&1
    else
        echo 'no supported HTTP client for candidate health check' >&2
        return 127
    fi
}

restore_release() {
    rollback_status="$?"
    trap - EXIT HUP INT TERM
    if [ "$rollback_active" = 1 ] && [ "$install_complete" != 1 ]; then
        echo "candidate install failed; restoring ${backup_dir}" >&2
        if [ "$web_only" != 1 ]; then
            "$remote_service" stop >/dev/null 2>&1 || true
            cp -p "${backup_dir}/quickstart" "$remote_binary" || true
            chmod 0755 "$remote_binary" 2>/dev/null || true
            if [ "$paired_guard" = 1 ]; then
                for item in guard hook; do
                    case "$item" in guard) dest="$guard_path" ;; hook) dest="$hook_path" ;; esac
                    if [ -f "${backup_dir}/${item}" ]; then cp -p "${backup_dir}/${item}" "${dest}.quickstart-restore" && mv "${dest}.quickstart-restore" "$dest" || true
                    elif [ -f "${backup_dir}/${item}.absent" ]; then rm -f "$dest"; fi
                done
            fi
        fi
        rm -rf "$remote_web_dir"
        cp -a "${backup_dir}/web" "$remote_web_dir" || true
        cp -p "${backup_dir}/main.htm" "$remote_template" || true
        if [ "$web_only" != 1 ]; then
            if [ -f "${backup_dir}/quickstart-state.keep" ]; then
                cp -p "${backup_dir}/quickstart-state.keep" "$keep_path" || true
            elif [ -f "${backup_dir}/quickstart-state.keep.absent" ]; then
                rm -f "$keep_path"
            fi
            "$remote_service" start >/dev/null 2>&1 || true
        fi
    fi
    rm -rf "$next_web" "$previous_web" "$template_next" "$stage_dir"
    exit "$rollback_status"
}
trap restore_release EXIT HUP INT TERM

command -v sha256sum >/dev/null
command -v unzip >/dev/null
command -v awk >/dev/null
if [ "$web_only" != 1 ]; then test -f "$binary_tmp"; fi
test -f "$web_zip_tmp"
test -f "$remote_template"
test -d "$remote_web_dir"
test -x "$remote_service"
# ZIP permissions depend on the build host umask. Validate the shared parent
# before touching it; normalize only the new, private QuickStart asset tree.
web_parent="$(dirname "$remote_web_dir")"
trust_root="${config_root%/}"
[ -n "$trust_root" ] || trust_root=/
while :; do
    case "$web_parent/" in "${trust_root%/}/"*) ;; *) echo 'WEB_INSTALL_PATH_UNTRUSTED' >&2; exit 1 ;; esac
    if [ -L "$web_parent" ] || [ ! -d "$web_parent" ] || \
        [ "$(stat -c %u "$web_parent")" != "$(id -u)" ] || \
        [ "$((0$(stat -c %a "$web_parent") & 0022))" -ne 0 ]; then
        echo "WEB_INSTALL_PATH_UNTRUSTED: ${web_parent}; candidate not installed" >&2
        exit 1
    fi
    [ "$web_parent" != "$trust_root" ] || break
    web_parent="$(dirname "$web_parent")"
done
# The private listener can be healthy while a legacy LuCI gateway still sends
# requests to TCP3038. Refuse that known incompatibility before replacing files
# or stopping the service; installing the platform adapter is a separate step.
case "$health_url" in unix:*)
    gateway="${config_root%/}/usr/lib/lua/luci/controller/istore_backend.lua"
    if [ ! -f "$gateway" ] || ! grep -Fq '/var/run/quickstart/http.sock' "$gateway" || \
        grep -Eq 'ISTOREOS_PORT[[:space:]]*=[[:space:]]*3038' "$gateway"; then
        echo "LUCI_UNIX_GATEWAY_REQUIRED: update the platform adapter at ${gateway}; candidate not installed" >&2
        exit 1
    fi
;; esac
[ ! -e "$backup_dir" ] || {
    echo "release backup already exists: ${backup_dir}" >&2
    exit 1
}

rm -rf "$stage_dir" "$next_web" "$previous_web" "$template_next"
mkdir -p "$stage_dir" "$backup_dir"
unzip -q "$web_zip_tmp" -d "$stage_dir"
if [ -n "$(find "$stage_web" ! -type d ! -type f -print)" ]; then
    echo 'WEB_ASSET_TYPE_UNTRUSTED: candidate not installed' >&2
    exit 1
fi
find "$stage_web" -type d -exec chmod 0755 {} \;
find "$stage_web" -type f -exec chmod 0644 {} \;
test -f "${stage_web}/index.js"
test -f "${stage_web}/i18n/en.json"

if [ "$web_only" = 1 ]; then
    actual_binary_sha="$(sha256sum "$remote_binary" | cut -d ' ' -f1)"
else
    actual_binary_sha="$(sha256sum "$binary_tmp" | cut -d ' ' -f1)"
fi
actual_index_sha="$(sha256sum "${stage_web}/index.js" | cut -d ' ' -f1)"
actual_en_sha="$(sha256sum "${stage_web}/i18n/en.json" | cut -d ' ' -f1)"
[ "$actual_binary_sha" = "$expected_binary_sha" ]
[ "$actual_index_sha" = "$expected_index_sha" ]
[ "$actual_en_sha" = "$expected_en_sha" ]
[ -z "$expected_style_sha" ] || [ "$(sha256sum "${stage_web}/style.css" | cut -d ' ' -f1)" = "$expected_style_sha" ]
[ -z "$expected_vendor_sha" ] || [ "$(sha256sum "${stage_web}/vendor.js" | cut -d ' ' -f1)" = "$expected_vendor_sha" ]

if [ "$paired_guard" = 1 ]; then
    [ "$(sha256sum "$guard_tmp" | cut -d ' ' -f1)" = "$expected_guard_sha" ]
    [ "$(sha256sum "$hook_tmp" | cut -d ' ' -f1)" = "$expected_hook_sha" ]
    chmod 0755 "$guard_tmp"
    [ "$("$guard_tmp" hotplug-version)" = quickstart-block-hotplug-guard-v3 ]
    grep -Fq 'quickstart-storage-guard' "$hook_tmp"
    # Reuse the service's no-symlink, ownership and permissions validator.
    # A successful HTTP smoke check cannot prove storage writes are usable.
    [ "$("$guard_tmp" hotplug-install-check "$config_root")" = quickstart-block-hotplug-install-check-ok-v1 ]
fi

awk -v version="$asset_version" '
    {
        lines[NR] = $0
        if ($0 ~ /^[[:space:]]*local asset_version = /) known = 1
        if ($0 ~ /local jsonc = require/) anchor = NR
    }
    END {
        if (!known && !anchor) exit 42
        for (i = 1; i <= NR; i++) {
            line = lines[i]
            if (line ~ /^[[:space:]]*local asset_version = /) {
                sub(/local asset_version = .*/, "local asset_version = \"" version "\"", line)
                print line
                continue
            }
            # The pre-versioned LuCI template has exactly these three assets.
            # Keep its system header/footer; only retire their fixed cache keys.
            if (!known && line ~ /\/luci-static\/quickstart\//)
                changed += gsub(/\?v=[A-Za-z0-9._-]+/, "?v=<%=asset_version%>", line)
            print line
            if (!known && i == anchor)
                print "local asset_version = \"" version "\""
        }
        if (!known && changed != 3) exit 42
    }
' "$remote_template" >"$template_next"
chmod 0644 "$template_next"

if [ "$paired_guard" = 1 ]; then
    for item in guard hook; do
        case "$item" in guard) dest="$guard_path" ;; hook) dest="$hook_path" ;; esac
        if [ -f "$dest" ]; then cp -p "$dest" "${backup_dir}/${item}"; else : >"${backup_dir}/${item}.absent"; fi
    done
fi
cp -p "$remote_binary" "${backup_dir}/quickstart"
cp -a "$remote_web_dir" "${backup_dir}/web"
cp -p "$remote_template" "${backup_dir}/main.htm"
if [ -f "$keep_path" ]; then
    cp -p "$keep_path" "${backup_dir}/quickstart-state.keep"
else
    : >"${backup_dir}/quickstart-state.keep.absent"
fi
{
    for config_name in network dhcp firewall eqos floatip; do
        config_path="${config_root%/}/etc/config/${config_name}"
        [ -f "$config_path" ] && sha256sum "$config_path"
    done
} >"${backup_dir}/config-sha.before"
opkg list-installed quickstart luci-app-quickstart luci-app-eqos >"${backup_dir}/packages.before" 2>/dev/null || true

mv "$stage_web" "$next_web"
rollback_active=1
if [ "$web_only" != 1 ]; then
    "$remote_service" stop
    cp "$binary_tmp" "${remote_binary}.quickstart-next"
    chmod 0755 "${remote_binary}.quickstart-next"
    mv "${remote_binary}.quickstart-next" "$remote_binary"
    if [ "$paired_guard" = 1 ]; then
        mkdir -p "$(dirname "$guard_path")" "$(dirname "$hook_path")"
        cp "$guard_tmp" "${guard_path}.quickstart-next"
        chmod 0755 "${guard_path}.quickstart-next"
        mv "${guard_path}.quickstart-next" "$guard_path"
        cp "$hook_tmp" "${hook_path}.quickstart-next"
        chmod 0644 "${hook_path}.quickstart-next"
        mv "${hook_path}.quickstart-next" "$hook_path"
    fi
fi
mv "$remote_web_dir" "$previous_web"
mv "$next_web" "$remote_web_dir"
mv "$template_next" "$remote_template"
# The binary rollout must preserve the new JSON configuration on a later
# sysupgrade, even when the appliance still has the old package metadata.
if [ "$web_only" != 1 ]; then
    mkdir -p "$(dirname "$keep_path")"
    printf '# Quickstart persistent configuration and recovery snapshots\n/etc/quickstart/\n' >"$keep_path"
    chmod 0644 "$keep_path"
    "$remote_service" start
fi

health_ok=0
attempt=1
while [ "$attempt" -le "$health_attempts" ]; do
    if "$remote_service" status >/dev/null 2>&1; then
        if [ "$health_url" = "-" ] || health_probe "$health_url"; then
            health_ok=1
            break
        fi
    fi
    sleep 1
    attempt=$((attempt + 1))
done
[ "$health_ok" = 1 ]

[ "$(sha256sum "$remote_binary" | cut -d ' ' -f1)" = "$expected_binary_sha" ]
[ "$(sha256sum "${remote_web_dir}/index.js" | cut -d ' ' -f1)" = "$expected_index_sha" ]
[ "$(sha256sum "${remote_web_dir}/i18n/en.json" | cut -d ' ' -f1)" = "$expected_en_sha" ]
grep -Fq "local asset_version = \"${asset_version}\"" "$remote_template"

{
    for config_name in network dhcp firewall eqos floatip; do
        config_path="${config_root%/}/etc/config/${config_name}"
        [ -f "$config_path" ] && sha256sum "$config_path"
    done
} >"${backup_dir}/config-sha.after"
cmp "${backup_dir}/config-sha.before" "${backup_dir}/config-sha.after"

if [ "$paired_guard" = 1 ]; then
    [ "$(sha256sum "$guard_path" | cut -d ' ' -f1)" = "$expected_guard_sha" ]
    [ "$(sha256sum "$hook_path" | cut -d ' ' -f1)" = "$expected_hook_sha" ]
    [ "$("$guard_path" hotplug-ready "$config_root")" = quickstart-block-hotplug-ready-ok-v1 ]
fi
install_complete=1
rollback_active=0
rm -rf "$previous_web" "$stage_dir"
if [ "$web_only" != 1 ]; then rm -f "$binary_tmp"; fi
rm -f "$web_zip_tmp"
trap - EXIT HUP INT TERM

printf 'backup=%s\n' "$backup_dir"
printf 'installed_binary_sha=%s\n' "$expected_binary_sha"
printf 'installed_index_sha=%s\n' "$expected_index_sha"
printf 'installed_en_sha=%s\n' "$expected_en_sha"
printf 'asset_version=%s\n' "$asset_version"
printf 'deploy ok\n'
