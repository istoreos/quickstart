#!/bin/sh
set -eu
umask 022

SCRIPT_DIR="$(CDPATH= cd -- "$(dirname "$0")" && pwd)"
test_root="$(mktemp -d)"
trap 'rm -r -- "$test_root"' EXIT HUP INT TERM

grep -Fq 'command -v uclient-fetch' "$SCRIPT_DIR/install-candidate-remote.sh"
grep -Fq -- "--header='X-Forwarded-Sid: deploy-smoke'" "$SCRIPT_DIR/install-candidate-remote.sh"

prepare_fixture() {
    fixture="$1"
    mkdir -p "$fixture/root/usr/sbin" "$fixture/root/www/luci-static/quickstart/i18n" \
        "$fixture/root/usr/lib/lua/luci/view/quickstart" "$fixture/root/etc/config" \
        "$fixture/input/luci-static/quickstart/i18n" "$fixture/backups" "$fixture/stage"
    printf 'old-binary\n' >"$fixture/root/usr/sbin/quickstart"
    chmod 0755 "$fixture/root/usr/sbin/quickstart"
    printf 'old-index\n' >"$fixture/root/www/luci-static/quickstart/index.js"
    printf '{"en":{"old":"Old"}}\n' >"$fixture/root/www/luci-static/quickstart/i18n/en.json"
    printf 'local asset_version = "old"\n' >"$fixture/root/usr/lib/lua/luci/view/quickstart/main.htm"
    for config_name in network dhcp firewall eqos floatip; do
        printf '%s-config\n' "$config_name" >"$fixture/root/etc/config/$config_name"
    done
    printf 'new-binary\n' >"$fixture/new-binary"
    printf 'new-index\n' >"$fixture/input/luci-static/quickstart/index.js"
    printf 'new-css\n' >"$fixture/input/luci-static/quickstart/style.css"
    printf 'new-vendor\n' >"$fixture/input/luci-static/quickstart/vendor.js"
    printf '{"en":{"new":"New"}}\n' >"$fixture/input/luci-static/quickstart/i18n/en.json"
    chmod 0775 "$fixture/input/luci-static/quickstart" "$fixture/input/luci-static/quickstart/i18n"
    chmod 0664 "$fixture/input/luci-static/quickstart/index.js"
    (cd "$fixture/input" && zip -qr "$fixture/web.zip" luci-static)
    cat >"$fixture/service" <<'EOF'
#!/bin/sh
state="${QUICKSTART_TEST_SERVICE_STATE:?}"
printf '%s\n' "$1" >>"$state.calls"
case "$1" in
    start|restart) printf running >"$state" ;;
    stop) printf stopped >"$state" ;;
    status) [ "$(cat "$state" 2>/dev/null || true)" = running ] ;;
    *) exit 2 ;;
esac
EOF
    chmod 0755 "$fixture/service"
    printf running >"$fixture/service.state"
}

run_installer() {
    fixture="$1"
    release="$2"
    health="$3"
    attempts="$4"
    web_only="${5:-0}"
    binary_sha="$(sha256sum "$fixture/new-binary" | cut -d ' ' -f1)"
    if [ "$web_only" = 1 ]; then binary_sha="$(sha256sum "$fixture/root/usr/sbin/quickstart" | cut -d ' ' -f1)"; fi
    index_sha="$(sha256sum "$fixture/input/luci-static/quickstart/index.js" | cut -d ' ' -f1)"
    en_sha="$(sha256sum "$fixture/input/luci-static/quickstart/i18n/en.json" | cut -d ' ' -f1)"
    style_sha="${QUICKSTART_TEST_STYLE_SHA:-$(sha256sum "$fixture/input/luci-static/quickstart/style.css" | cut -d ' ' -f1)}"
    vendor_sha="$(sha256sum "$fixture/input/luci-static/quickstart/vendor.js" | cut -d ' ' -f1)"
    set --
    if [ "${QUICKSTART_TEST_PAIR:-0}" = 1 ]; then
        mkdir -p "$fixture/root/usr/libexec" "$fixture/root/etc/hotplug.d/block"
        printf 'old-guard\n' >"$fixture/root/usr/libexec/quickstart-storage-guard"
        printf 'old-hook\n' >"$fixture/root/etc/hotplug.d/block/10-mount"
        cat >"$fixture/new-guard" <<'EOF'
#!/bin/sh
case "$1" in
    hotplug-version) printf 'quickstart-block-hotplug-guard-v3\n' ;;
    hotplug-install-check)
        [ "${QUICKSTART_TEST_GUARD_FAIL:-}" != install ] || exit 1
        printf 'quickstart-block-hotplug-install-check-ok-v1\n' ;;
    hotplug-ready)
        [ "${QUICKSTART_TEST_GUARD_FAIL:-}" != ready ] || exit 1
        printf 'quickstart-block-hotplug-ready-ok-v1\n' ;;
    *) exit 2 ;;
esac
EOF
        printf '# quickstart-storage-guard\n' >"$fixture/new-hook"
        set -- "$fixture/new-guard" "$fixture/new-hook" "$(sha256sum "$fixture/new-guard" | cut -d ' ' -f1)" "$(sha256sum "$fixture/new-hook" | cut -d ' ' -f1)"
    fi
    QUICKSTART_TEST_SERVICE_STATE="$fixture/service.state" \
        "$SCRIPT_DIR/install-candidate-remote.sh" \
        "$release" "$fixture/new-binary" "$fixture/web.zip" \
        "$fixture/root/usr/sbin/quickstart" "$fixture/root/www/luci-static/quickstart" \
        "$fixture/root/usr/lib/lua/luci/view/quickstart/main.htm" "$fixture/backups" \
        "$fixture/service" "$binary_sha" "$index_sha" "$en_sha" "0.14.0-test" \
        "$health" "$fixture/stage" "$attempts" "$fixture/root" "$style_sha" "$vendor_sha" "$web_only" "$@"
}

success_fixture="$test_root/success"
prepare_fixture "$success_fixture"
run_installer "$success_fixture" success - 1 >/dev/null
grep -Fqx 'new-binary' "$success_fixture/root/usr/sbin/quickstart"
grep -Fqx 'new-index' "$success_fixture/root/www/luci-static/quickstart/index.js"
grep -Fq 'local asset_version = "0.14.0-test"' "$success_fixture/root/usr/lib/lua/luci/view/quickstart/main.htm"
grep -Fqx 'old-binary' "$success_fixture/backups/success/quickstart"
cmp "$success_fixture/backups/success/config-sha.before" "$success_fixture/backups/success/config-sha.after"
grep -Fxq '/etc/quickstart/' "$success_fixture/root/lib/upgrade/keep.d/quickstart-state"
[ "$(stat -c %a "$success_fixture/root/www/luci-static/quickstart")" = 755 ]
[ "$(stat -c %a "$success_fixture/root/www/luci-static/quickstart/i18n")" = 755 ]
[ "$(stat -c %a "$success_fixture/root/www/luci-static/quickstart/index.js")" = 644 ]

web_parent_fixture="$test_root/web-parent-untrusted"
prepare_fixture "$web_parent_fixture"
chmod 0775 "$web_parent_fixture/root/www/luci-static"
if run_installer "$web_parent_fixture" web-parent-untrusted - 1 >"$web_parent_fixture/denial" 2>&1; then
    echo 'writable shared web parent accepted' >&2; exit 1
fi
grep -Fq WEB_INSTALL_PATH_UNTRUSTED "$web_parent_fixture/denial"
grep -Fxq old-index "$web_parent_fixture/root/www/luci-static/quickstart/index.js"
[ ! -e "$web_parent_fixture/service.state.calls" ]
[ ! -e "$web_parent_fixture/backups/web-parent-untrusted" ]

gateway_fixture="$test_root/legacy-gateway"
prepare_fixture "$gateway_fixture"
mkdir -p "$gateway_fixture/root/usr/lib/lua/luci/controller"
printf 'local ISTOREOS_PORT = 3038\n' >"$gateway_fixture/root/usr/lib/lua/luci/controller/istore_backend.lua"
if run_installer "$gateway_fixture" legacy-gateway unix:/not-reached.sock 1 >"$gateway_fixture/denial" 2>&1; then
    echo 'legacy TCP gateway accepted by Unix candidate' >&2; exit 1
fi
grep -Fq LUCI_UNIX_GATEWAY_REQUIRED "$gateway_fixture/denial"
grep -Fxq old-binary "$gateway_fixture/root/usr/sbin/quickstart"
grep -Fxq old-index "$gateway_fixture/root/www/luci-static/quickstart/index.js"
[ ! -e "$gateway_fixture/service.state.calls" ]
[ ! -e "$gateway_fixture/backups/legacy-gateway" ]

rollback_fixture="$test_root/rollback"
prepare_fixture "$rollback_fixture"
set +e
run_installer "$rollback_fixture" rollback http://127.0.0.1:1 1 >/dev/null 2>&1
rollback_status=$?
set -e
[ "$rollback_status" -ne 0 ]
grep -Fqx 'old-binary' "$rollback_fixture/root/usr/sbin/quickstart"
grep -Fqx 'old-index' "$rollback_fixture/root/www/luci-static/quickstart/index.js"
grep -Fq 'local asset_version = "old"' "$rollback_fixture/root/usr/lib/lua/luci/view/quickstart/main.htm"
[ "$(cat "$rollback_fixture/service.state")" = running ]
[ ! -e "$rollback_fixture/root/lib/upgrade/keep.d/quickstart-state" ]

keep_fixture="$test_root/keep-rollback"
prepare_fixture "$keep_fixture"
mkdir -p "$keep_fixture/root/lib/upgrade/keep.d"
printf '/etc/quickstart/custom.json\n' >"$keep_fixture/root/lib/upgrade/keep.d/quickstart-state"
if run_installer "$keep_fixture" keep-rollback http://127.0.0.1:1 1 >/dev/null 2>&1; then
    echo 'unhealthy candidate accepted' >&2; exit 1
fi
grep -Fxq '/etc/quickstart/custom.json' "$keep_fixture/root/lib/upgrade/keep.d/quickstart-state"


legacy_fixture="$test_root/legacy"
prepare_fixture "$legacy_fixture"
cat >"$legacy_fixture/root/usr/lib/lua/luci/view/quickstart/main.htm" <<'EOF'
<%+header%>
local jsonc = require "luci.jsonc"
window.vue_lang_data = '/luci-static/quickstart/i18n/<%=lang%>.json?v=0.8.17-r1';
<script type="module" src="/luci-static/quickstart/index.js?v=0.8.17-r1"></script>
<link href="/luci-static/quickstart/style.css?v=0.8.17-r1">
<%+footer%>
EOF
run_installer "$legacy_fixture" legacy - 1 >/dev/null
grep -Fq 'local asset_version = "0.14.0-test"' "$legacy_fixture/root/usr/lib/lua/luci/view/quickstart/main.htm"
[ "$(grep -c '?v=<%=asset_version%>' "$legacy_fixture/root/usr/lib/lua/luci/view/quickstart/main.htm")" = 3 ]
grep -Fq '<%+header%>' "$legacy_fixture/root/usr/lib/lua/luci/view/quickstart/main.htm"
grep -Fq '?v=0.8.17-r1' "$legacy_fixture/backups/legacy/main.htm"
echo 'candidate installer modern/legacy success and rollback ok'

css_fixture="$test_root/css-mismatch"
prepare_fixture "$css_fixture"
if QUICKSTART_TEST_STYLE_SHA=incorrect run_installer "$css_fixture" css-mismatch - 1 >/dev/null 2>&1; then
    echo 'installer accepted mismatched CSS' >&2; exit 1
fi
grep -Fqx 'old-binary' "$css_fixture/root/usr/sbin/quickstart"
echo 'CSS mismatch rejected before changing installed candidate'

indented_fixture="$test_root/indented"
prepare_fixture "$indented_fixture"
cat >"$indented_fixture/root/usr/lib/lua/luci/view/quickstart/main.htm" <<'EOF'
<%+header%>
    local jsonc = require "luci.jsonc"
    local asset_version = "old"
<%+footer%>
EOF
run_installer "$indented_fixture" indented - 1 >/dev/null
[ "$(grep -c 'local asset_version =' "$indented_fixture/root/usr/lib/lua/luci/view/quickstart/main.htm")" = 1 ]
grep -Fqx '    local asset_version = "0.14.0-test"' "$indented_fixture/root/usr/lib/lua/luci/view/quickstart/main.htm"
echo 'Indented cache key updated without a shadowing declaration'

# UI-only releases must not replace/restart the running backend or rewrite keep.d.
web_fixture="$test_root/web-only"
prepare_fixture "$web_fixture"
mkdir -p "$web_fixture/root/lib/upgrade/keep.d"
printf '/etc/quickstart/original.json\n' >"$web_fixture/root/lib/upgrade/keep.d/quickstart-state"
run_installer "$web_fixture" web-only - 1 1 >/dev/null
grep -Fqx 'old-binary' "$web_fixture/root/usr/sbin/quickstart"
grep -Fqx 'new-index' "$web_fixture/root/www/luci-static/quickstart/index.js"
grep -Fxq '/etc/quickstart/original.json' "$web_fixture/root/lib/upgrade/keep.d/quickstart-state"
! grep -Eq '^(stop|start|restart)$' "$web_fixture/service.state.calls"
test -f "$web_fixture/new-binary"
web_rollback="$test_root/web-rollback"
prepare_fixture "$web_rollback"
if run_installer "$web_rollback" web-rollback http://127.0.0.1:1 1 1 >/dev/null 2>&1; then
    echo 'unhealthy web-only candidate accepted' >&2; exit 1
fi
grep -Fqx 'old-index' "$web_rollback/root/www/luci-static/quickstart/index.js"
grep -Fqx 'old-binary' "$web_rollback/root/usr/sbin/quickstart"
! grep -Eq '^(stop|start|restart)$' "$web_rollback/service.state.calls"
printf 'web-only release and rollback preserve backend process boundary\n'

paired_fixture="$test_root/paired"
prepare_fixture "$paired_fixture"
QUICKSTART_TEST_PAIR=1 run_installer "$paired_fixture" paired - 1 >/dev/null
grep -Fqx 'old-guard' "$paired_fixture/backups/paired/guard"
cmp "$paired_fixture/new-guard" "$paired_fixture/root/usr/libexec/quickstart-storage-guard"
cmp "$paired_fixture/new-hook" "$paired_fixture/root/etc/hotplug.d/block/10-mount"
paired_failure="$test_root/paired-failure"
prepare_fixture "$paired_failure"
if QUICKSTART_TEST_PAIR=1 run_installer "$paired_failure" paired-failure http://127.0.0.1:1 1 >/dev/null 2>&1; then
    echo 'paired failure was accepted' >&2; exit 1
fi
grep -Fxq old-guard "$paired_failure/root/usr/libexec/quickstart-storage-guard"
grep -Fxq old-hook "$paired_failure/root/etc/hotplug.d/block/10-mount"
grep -Fxq old-binary "$paired_failure/root/usr/sbin/quickstart"
echo 'paired guard deployment and rollback passed'

# An untrusted installation path must stop before replacing or restarting.
untrusted_fixture="$test_root/untrusted"
prepare_fixture "$untrusted_fixture"
if QUICKSTART_TEST_PAIR=1 QUICKSTART_TEST_GUARD_FAIL=install run_installer "$untrusted_fixture" untrusted - 1 >/dev/null 2>&1; then
    echo 'untrusted guard installation was accepted' >&2; exit 1
fi
grep -Fxq old-binary "$untrusted_fixture/root/usr/sbin/quickstart"
grep -Fxq old-index "$untrusted_fixture/root/www/luci-static/quickstart/index.js"
grep -Fxq old-guard "$untrusted_fixture/root/usr/libexec/quickstart-storage-guard"
test ! -e "$untrusted_fixture/service.state.calls"

# Runtime component/path/protocol rejection must restore the paired release.
unready_fixture="$test_root/unready"
prepare_fixture "$unready_fixture"
if QUICKSTART_TEST_PAIR=1 QUICKSTART_TEST_GUARD_FAIL=ready run_installer "$unready_fixture" unready - 1 >/dev/null 2>&1; then
    echo 'unready installed guard was accepted' >&2; exit 1
fi
grep -Fxq old-binary "$unready_fixture/root/usr/sbin/quickstart"
grep -Fxq old-index "$unready_fixture/root/www/luci-static/quickstart/index.js"
grep -Fxq old-guard "$unready_fixture/root/usr/libexec/quickstart-storage-guard"
grep -Fxq old-hook "$unready_fixture/root/etc/hotplug.d/block/10-mount"
grep -Fxq running "$unready_fixture/service.state"
echo 'guard pre-install rejection and runtime rejection rollback passed'
