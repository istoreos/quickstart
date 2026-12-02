#!/bin/sh
set -eu
SCRIPT_DIR="$(CDPATH= cd -- "$(dirname "$0")" && pwd)"
. "${SCRIPT_DIR}/common.sh"
load_target_env

arch="$(remote_shell 'uname -m')"
case "$arch" in
    aarch64) arch=arm64 ;;
    x86_64) arch=amd64 ;;
    *) die "test deployment currently supports aarch64 and x86_64; found ${arch}" ;;
esac
GOARCH="$arch" "${SCRIPT_DIR}/build-backend.sh"
npm --prefix "${PROJECT_ROOT}/web" run build
work="${BUILD_DIR}/test-instance"
mkdir -p "$work"
remote_shell 'cat /usr/lib/lua/luci/view/quickstart/main.htm' >"${work}/main.original.htm"
remote_shell 'cat /usr/lib/lua/luci/controller/istore_backend.lua' >"${work}/proxy.original.lua"
python3 "${SCRIPT_DIR}/test-instance/package.py" "$LOCAL_WEB_ZIP" "$work"

# A unique staging directory avoids clobbering another upload.
stage="/tmp/quickstart-test-$(date -u +%Y%m%d%H%M%S)-$$"
remote_shell "mkdir -m 700 '$stage'"
copy_to_remote "${BUILD_DIR}/quickstart.${arch}" "${stage}/quickstart-test"
for item in web.zip main.htm istore_test_backend.lua version; do
    copy_to_remote "${work}/${item}" "${stage}/${item}"
done
copy_to_remote "${SCRIPT_DIR}/test-instance/quickstart_test.lua" "${stage}/quickstart_test.lua"
copy_to_remote "${SCRIPT_DIR}/test-instance/quickstart-test.init" "${stage}/quickstart-test.init"
copy_to_remote "${SCRIPT_DIR}/test-instance/install.sh" "${stage}/install.sh"
remote_shell "sh '${stage}/install.sh' '${stage}'"
log "test deployment ready: /cgi-bin/luci/admin/quickstart_test"
