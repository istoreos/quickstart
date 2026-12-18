import importlib.util
from pathlib import Path
import unittest

spec = importlib.util.spec_from_file_location("repair", Path(__file__).with_name("repair-storage-service-hooks.py"))
repair = importlib.util.module_from_spec(spec)
spec.loader.exec_module(repair)


class RepairTests(unittest.TestCase):
    def test_only_exact_injection_can_be_reversed(self):
        for service in repair.SERVICES:
            original = b"#!/bin/sh /etc/rc.common\nstart_service() {\n"
            if service == "dockerd":
                original += b"\tprocd_set_param command /usr/bin/dockerd\n\tprocd_set_param command /usr/bin/dockerd --config-file=custom\n"
                changed = original.replace(b"command /usr/bin/dockerd", b"command " + repair.GUARD + b" run")
            else:
                mode = b"host-check" if service == "lighthost" else b"host-incus-check"
                changed = original.replace(b"start_service() {\n", b"start_service() {\n\t" + repair.GUARD + b" " + mode + b" || return 1\n")
            self.assertEqual(repair.undo(service, changed, original), original)
            with self.assertRaises(ValueError):
                repair.undo(service, changed + b"# another admin's edit\n", original)
            with self.assertRaises(ValueError):
                repair.undo(service, changed, None)
            self.assertIsNone(repair.undo(service, original, original))
            self.assertIsNone(repair.undo(service, original + b"# upgraded native script\n", original))


if __name__ == "__main__":
    unittest.main()
