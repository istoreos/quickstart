#!/usr/bin/env python3
"""Bounded Web-only C3 install via the existing installer, with full business preservation."""
import hashlib
import importlib.util
import json
from pathlib import Path
import shlex
import subprocess
import zipfile

BASE = Path("docs/product/storage-production-20261130/ui-coverage-20261205")
OUT = BASE / "consumer-c3-20261206"
BUILD = Path("/var/cache/build-cache/users/911/projects/quickstart-a3f8f863209c/work/consumer-c2-r1/web/luci-static/quickstart")


def sha(file):
    with Path(file).open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def capture(name):
    destination = OUT / name
    destination.mkdir()
    subprocess.run(["python3", "scripts/ops/storage-ui-readonly-preservation.py", str(destination), "before"], check=True)
    return json.loads((destination / "before.json").read_text())["facts"]


def main():
    for milestone, run, count in [("c1", "r3", 145), ("c2", "r1", 108)]:
        root = BASE / ("consumer-" + milestone + "-20261206")
        report = json.loads((root / run / "browser/review.json").read_text())
        assert report["status"].startswith("passed-candidate") and len(report["checks"]) == count
        assert report["errors"] == report["blocked"] == []
        for file, expected in json.loads((root / "source.json").read_text())["files"].items():
            if file.startswith("web/"):
                assert sha(file) == expected, "candidate product source changed; reverify"
    assert subprocess.check_output(["git", "diff", "HEAD", "--", "web", "backend"], text=True) == ""
    source = subprocess.check_output(["git", "rev-parse", "HEAD"], text=True).strip()
    spec = importlib.util.spec_from_file_location("private", "/tmp/qs-storage-api-30-7-private.py")
    native = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(native)
    before = capture("pre-install")
    assert native.remote("/usr/libexec/quickstart-storage-guard hotplug-install-check /").strip() == "quickstart-block-hotplug-install-check-ok-v1"
    old_hashes = dict((line.split()[1], line.split()[0]) for line in before["installedHashes"].splitlines())
    assert old_hashes["/usr/sbin/quickstart"] == "b4fad053ed09c2b7aeed0df98df16c7397ef29ef89b6c4490009dcebe5716a33"
    files = sorted(p for p in BUILD.rglob("*") if p.is_file())
    assert len(files) == 40 and not any(p.is_symlink() for p in files)
    hashes = {str(p.relative_to(BUILD)): sha(p) for p in files}
    archive = OUT / "web.zip"
    with zipfile.ZipFile(archive, "x", zipfile.ZIP_DEFLATED) as bundle:
        for file in files:
            bundle.write(file, "luci-static/quickstart/" + str(file.relative_to(BUILD)))
    manifest = dict(line.split("=", 1) for line in native.remote("cat /usr/share/quickstart/MANIFEST").splitlines())
    original_manifest = OUT / "MANIFEST-before"
    original_manifest.write_text("".join(k + "=" + v + "\n" for k, v in manifest.items()))
    asset = "0.18.1-test20261204a-ui-" + hashlib.sha256(json.dumps(hashes, sort_keys=True).encode()).hexdigest()[:12]
    manifest.update(web_git_sha=source, asset_version=asset)
    for key, file in [("web.index.js", "index.js"), ("web.i18n.en.json", "i18n/en.json"), ("web.style.css", "style.css"), ("web.vendor.js", "vendor.js")]:
        manifest[key] = hashes[file]
    manifest_file = OUT / "MANIFEST"
    manifest_file.write_text("".join(k + "=" + v + "\n" for k, v in manifest.items()))
    release = "storage-consumer-ui-20261206-" + source[:8]
    stage = "/tmp/" + release
    record = {"status": "installing-Web-only", "source": source, "bootId": before["bootId"], "assetVersion": asset,
              "files": hashes, "zipSHA256": sha(archive), "backup": "/root/quickstart-backups/" + release,
              "serviceRestarts": 0, "storageApplyCount": 0, "rebootRequests": 0, "SDKQualified": False}

    def save():
        (OUT / "deploy.json").write_text(json.dumps(record, indent=2) + "\n")

    try:
        save()
        native.remote("set -eu\numask 077\nmkdir " + stage + "\ncp -p /usr/share/quickstart/MANIFEST " + stage + "/MANIFEST-before")
        for file, name in [(archive, "web.zip"), (Path("scripts/ops/install-candidate-remote.sh"), "install.sh"), (manifest_file, "MANIFEST")]:
            subprocess.run(["scp", "-O", "-o", "BatchMode=yes", str(file), "root@192.168.30.7:" + stage + "/" + name], check=True, capture_output=True)
        native.remote("chmod 755 " + stage + "/install.sh")
        assert native.remote("cat /proc/sys/kernel/random/boot_id").strip() == before["bootId"]
        args = [stage + "/install.sh", release, "-", stage + "/web.zip", "/usr/sbin/quickstart", "/www/luci-static/quickstart",
                "/usr/lib/lua/luci/view/quickstart/main.htm", "/root/quickstart-backups", "/etc/init.d/quickstart",
                old_hashes["/usr/sbin/quickstart"], hashes["index.js"], hashes["i18n/en.json"], asset,
                "unix:/var/run/quickstart/http.sock", "/tmp/quickstart-candidates", "10", "/", hashes["style.css"], hashes["vendor.js"], "1"]
        result = subprocess.run(native.SSH + [shlex.join(args)], text=True, capture_output=True, timeout=120)
        (OUT / "install.log").write_text(result.stdout + result.stderr)
        assert result.returncode == 0, "installer stopped; preserve backup and inspect"
        native.remote("set -eu\ncp -p " + stage + "/MANIFEST-before " + record["backup"] + "/MANIFEST\ncp " + stage + "/MANIFEST /usr/share/quickstart/MANIFEST\nchmod 644 /usr/share/quickstart/MANIFEST\nsync")
        after = capture("post-install")
        actual_hashes = dict((line.split()[1], line.split()[0]) for line in after["installedHashes"].splitlines())
        assert all(actual_hashes["/www/luci-static/quickstart/" + name] == expected for name, expected in hashes.items())
        assert actual_hashes["/usr/share/quickstart/MANIFEST"] == sha(manifest_file)
        assert all(actual_hashes[name] == old_hashes[name] for name in ["/usr/sbin/quickstart", "/usr/libexec/quickstart-storage-guard"])
        assert {k: v for k, v in before.items() if k != "installedHashes"} == {k: v for k, v in after.items() if k != "installedHashes"}
        record.update(status="passed-native-consumer-Web-only-install", checks=["40 Web files and manifest read back exactly", "backend/guard unchanged", "two boots, 30 original tasks, business configuration/UUID/full mounts unchanged", "same service PID; monitoring semantics unchanged except sampledAt"])
        save()
    except BaseException as error:
        record.update(status="stopped-preserve-install-backup", error=str(error))
        save()
        raise
    print(json.dumps({"status": record["status"], "files": len(files), "storageApplyCount": 0}))


if __name__ == "__main__":
    main()
