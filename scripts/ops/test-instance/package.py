#!/usr/bin/env python3
"""Namespace a candidate and the device's LuCI integration for a test instance."""
import hashlib
import pathlib
import sys
import zipfile


def replace_once(text, old, new):
    if text.count(old) != 1:
        raise ValueError(f"Unsupported LuCI integration: expected one {old!r}")
    return text.replace(old, new, 1)


def package(archive, work):
    replacements = {
        # Vite preload maps also use paths without a leading slash.
        "luci-static/quickstart/": "luci-static/quickstart-test/",
        "/cgi-bin/luci/istore": "/cgi-bin/luci/istore_test",
        "/cgi-bin/luci/admin/quickstart": "/cgi-bin/luci/admin/quickstart_test",
    }
    with zipfile.ZipFile(archive) as source, zipfile.ZipFile(work / "web.zip", "w", zipfile.ZIP_DEFLATED) as target:
        for item in source.infolist():
            if item.filename == "luci-static/" and item.is_dir():
                continue
            if not item.filename.startswith("luci-static/quickstart/") or ".." in pathlib.PurePosixPath(item.filename).parts:
                raise ValueError(f"Unexpected candidate asset: {item.filename}")
            data = source.read(item)
            if pathlib.Path(item.filename).suffix in {".js", ".css", ".html"}:
                text = data.decode()
                for old, new in replacements.items():
                    text = text.replace(old, new)
                data = text.encode()
            target.writestr(item.filename.replace("luci-static/quickstart/", "luci-static/quickstart-test/", 1), data)

    version = "test-" + hashlib.sha256((work / "web.zip").read_bytes()).hexdigest()[:12]
    template = (work / "main.original.htm").read_text()
    import re
    template, count = re.subn(r'local asset_version = "[^"]*"', f'local asset_version = "{version}"', template)
    if count != 1:
        raise ValueError("Expected versioned Quickstart template")
    template = template.replace("/luci-static/quickstart/", "/luci-static/quickstart-test/")
    template = replace_once(template, '<div id="app">', '<script>document.title = "Quickstart 测试版 · iStoreOS";</script><div role="status" id="quickstart-test-label" style="position:fixed;bottom:12px;right:12px;pointer-events:none;z-index:2147483647;background:#fff3cd;color:#664d03;border:1px solid #e5c55b;border-radius:6px;padding:5px 10px;font-size:12px">测试版 · 真实设备 · ' + version + '</div>\n<div id="app">')
    (work / "main.htm").write_text(template)

    proxy = (work / "proxy.original.lua").read_text()
    proxy = replace_once(proxy, 'module("luci.controller.istore_backend",', 'module("luci.controller.istore_test_backend",')
    proxy = replace_once(proxy, 'local ISTOREOS_PORT = 3038', 'local ISTOREOS_PORT = 3039')
    proxy = replace_once(proxy, 'entry({"istore"},', 'entry({"istore_test"},')
    proxy = replace_once(proxy, 'http.getenv("REQUEST_URI")', '(http.getenv("REQUEST_URI"):gsub("^/cgi%-bin/luci/istore_test/", "/cgi-bin/luci/istore/", 1))')
    (work / "istore_test_backend.lua").write_text(proxy)
    (work / "version").write_text(version + "\n")


if __name__ == "__main__":
    package(pathlib.Path(sys.argv[1]), pathlib.Path(sys.argv[2]))
