#!/bin/sh
set -eu
stage="$1"
case "$stage" in /tmp/quickstart-test-*) ;; *) exit 2 ;; esac
base=/root/quickstart-test
assets=/www/luci-static/quickstart-test
view=/usr/lib/lua/luci/view/quickstart_test
controller=/usr/lib/lua/luci/controller/quickstart_test.lua
proxy=/usr/lib/lua/luci/controller/istore_test_backend.lua
service=/etc/init.d/quickstart-test
backup="/root/quickstart-test-backups/$(basename "$stage")"
mkdir -p "$backup" "$stage/unpacked"
unzip -q "$stage/web.zip" -d "$stage/unpacked"
test -s "$stage/unpacked/luci-static/quickstart-test/index.js"
chmod 755 "$stage/quickstart-test"
"$stage/quickstart-test" serve --help | grep -q no-policy-reconciliation
lua -e "assert(loadfile('$stage/quickstart_test.lua')); assert(loadfile('$stage/istore_test_backend.lua'))"
# Do not take over an unrelated listener on the reserved test port.
if netstat -lnt | grep -q '127.0.0.1:3039 '; then
    test -x "$service"
    "$service" status >/dev/null
fi

paths="$base $assets $view $controller $proxy $service"
for file in $paths; do
    if [ -e "$file" ]; then
        mkdir -p "$backup$(dirname "$file")"
        cp -a "$file" "$backup$file"
    fi
done
was_running=0
was_enabled=0
if [ -x "$service" ]; then
    "$service" status >/dev/null 2>&1 && was_running=1
    "$service" enabled >/dev/null 2>&1 && was_enabled=1
fi
rollback() {
    result=$?
    trap - EXIT HUP INT TERM
    [ ! -x "$service" ] || "$service" stop || true
    [ ! -x "$service" ] || "$service" disable || true
    for file in $paths; do
        rm -rf "$file"
        [ ! -e "$backup$file" ] || cp -a "$backup$file" "$file"
    done
    rm -f /tmp/luci-indexcache
    rm -rf /tmp/luci-modulecache
    if [ "$was_enabled" = 1 ]; then "$service" enable; fi
    if [ "$was_running" = 1 ]; then "$service" start; fi
    echo "test install failed; previous test files restored from $backup" >&2
    exit "$result"
}
trap rollback EXIT HUP INT TERM
[ ! -x "$service" ] || "$service" stop
rm -rf "$assets" "$view"
mkdir -p "$base" "$view"
cp "$stage/quickstart-test" "$base/quickstart-test"
cp "$stage/version" "$base/version"
cp -a "$stage/unpacked/luci-static/quickstart-test" "$assets"
chmod -R a+rX "$assets"
cp "$stage/main.htm" "$view/main.htm"
cp "$stage/quickstart_test.lua" "$controller"
cp "$stage/istore_test_backend.lua" "$proxy"
cp "$stage/quickstart-test.init" "$service"
chmod 755 "$service" "$base/quickstart-test"
chmod 644 "$controller" "$proxy" "$view/main.htm"
rm -f /tmp/luci-indexcache
rm -rf /tmp/luci-modulecache
"$service" start
attempt=0
while ! "$service" status >/dev/null 2>&1; do
    attempt=$((attempt + 1))
    [ "$attempt" -lt 10 ]
    sleep 1
done
cmp "$stage/quickstart-test" "$base/quickstart-test"
"$service" enable
trap - EXIT HUP INT TERM
echo "test backup=$backup"
echo "test version=$(cat "$base/version")"
echo "test service ready on 127.0.0.1:3039"
rm -rf "$stage"
