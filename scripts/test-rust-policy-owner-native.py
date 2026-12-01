#!/usr/bin/env python3
"""Run selected synthetic policy lifecycle tests on the authorized Linux host.

Consumes SSD-built linux/arm64 Go test binaries. Never starts the real backend,
changes service configuration, or sends an external Webhook.
"""

import argparse
import hashlib
import json
from pathlib import Path
import secrets
import shlex
import subprocess
import time


def execute(arguments, timeout=120):
    result = subprocess.run(arguments, capture_output=True, text=True, timeout=timeout)
    return {"command": arguments, "returncode": result.returncode, "output": result.stdout + result.stderr}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--host", default="root@192.168.3.117")
    parser.add_argument("--build-evidence", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    arguments = parser.parse_args()
    build = json.loads(arguments.build_evidence.read_text())
    if not build["passed"] or len(build["binaries"]) != 2:
        raise SystemExit("expected two passing cross-build entries")
    binaries = []
    for entry in build["binaries"]:
        binary = Path(entry["binaryPath"])
        if entry["target"] != "linux/arm64" or hashlib.sha256(binary.read_bytes()).hexdigest() != entry["sha256"]:
            raise SystemExit("binary target/hash mismatch")
        binaries.append(binary)

    evidence = {"timestamp": int(time.time()), "host": arguments.host, "binarySha256": [entry["sha256"] for entry in build["binaries"]], "commands": [], "passed": False, "productionReplacement": False, "externalWebhookSent": False, "lowMemoryBudgetPassed": False}
    ssh = ["ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5", arguments.host]

    def remote(argv):
        result = execute([*ssh, shlex.join(argv)])
        evidence["commands"].append(result)
        if result["returncode"] != 0:
            raise RuntimeError("remote test/check failed; see recorded output")
        return result["output"]

    fingerprint = 'for qs_cfg in network dhcp wireless firewall quickstart; do qs_path="/etc/config/$qs_cfg"; if [ -f "$qs_path" ]; then sha256sum "$qs_path"; else printf "missing %s\\n" "$qs_path"; fi; done'
    directory = "/tmp/quickstart-m5-owner-" + secrets.token_hex(6)
    created = False
    try:
        architecture = remote(["uname", "-m"]).strip()
        if architecture != "aarch64":
            raise RuntimeError("expected the arm64 test host")
        evidence["configBefore"] = remote(["sh", "-c", fingerprint])
        remote(["mkdir", "-m", "700", directory])
        created = True
        copy = execute(["scp", "-O", *map(str, binaries), arguments.host + ":" + directory + "/"])
        evidence["commands"].append(copy)
        if copy["returncode"] != 0:
            raise RuntimeError("copy failed")
        remote(["chmod", "700", directory + "/service.test", directory + "/serve.test"])
        for name, pattern in [
            ("service", "^Test(PolicyExecutionLease|AccessReconciliationStartup|PolicyWorker|QuotaCollectorClose|PolicyProducer|Webhook|QuotaAudit|NetworkAudit)"),
            ("serve", "^Test(ServeOwner|RequestAdmission|UnixListener|UnixHTTP)"),
        ]:
            output = remote(["env", "TMPDIR=" + directory, directory + "/" + name + ".test", "-test.run=" + pattern, "-test.count=1", "-test.v"])
            evidence[name + "TopLevelTests"] = sum(line.startswith("--- PASS: Test") for line in output.splitlines())
            if not evidence[name + "TopLevelTests"]:
                raise RuntimeError("native selection ran no tests")
            print(name, "native tests passed:", evidence[name + "TopLevelTests"], flush=True)
        evidence["configAfter"] = remote(["sh", "-c", fingerprint])
        evidence["realConfigChanged"] = evidence["configBefore"] != evidence["configAfter"]
        evidence["passed"] = not evidence["realConfigChanged"]
    except Exception as error:
        evidence["failure"] = str(error)
    finally:
        if created:
            try:
                cleanup = execute([*ssh, shlex.join(["rm", "-rf", "--", directory])])
            except Exception as error:
                cleanup = {"returncode": -1, "output": str(error)}
            evidence["cleanup"] = cleanup
            if cleanup["returncode"] != 0:
                evidence["passed"] = False
        arguments.output.parent.mkdir(parents=True, exist_ok=True)
        arguments.output.write_text(json.dumps(evidence, ensure_ascii=False, indent=2) + "\n")
    raise SystemExit(0 if evidence["passed"] else 1)


if __name__ == "__main__":
    main()
