import pathlib
import tempfile
import unittest
import zipfile

from package import package


class PackageTest(unittest.TestCase):
    def test_namespaces_candidate_without_changing_source_or_authentication(self):
        with tempfile.TemporaryDirectory() as directory:
            root = pathlib.Path(directory)
            archive = root / "source.zip"
            with zipfile.ZipFile(archive, "w") as target:
                target.writestr("luci-static/", b"")
                target.writestr("luci-static/quickstart/index.js", 'import "/luci-static/quickstart/app.js";fetch("/cgi-bin/luci/istore/home/v1/layout/")')
                target.writestr("luci-static/quickstart/app.js", 'const home="/cgi-bin/luci/admin/quickstart";const deps=["luci-static/quickstart/onboarding.js"]')
            original = archive.read_bytes()
            (root / "main.original.htm").write_text('local asset_version = "old"\n<div id="app">')
            (root / "proxy.original.lua").write_text('module("luci.controller.istore_backend", package.seeall)\nlocal ISTOREOS_PORT = 3038\nentry({"istore"}, call("istore_backend"))\nlocal uri = http.getenv("REQUEST_URI")\nlocal sid, sdat = get_session()\n')
            package(archive, root)
            self.assertEqual(original, archive.read_bytes())
            with zipfile.ZipFile(root / "web.zip") as output:
                self.assertEqual(set(output.namelist()), {"luci-static/quickstart-test/index.js", "luci-static/quickstart-test/app.js"})
                entry = output.read("luci-static/quickstart-test/index.js").decode()
                self.assertIn('"/luci-static/quickstart-test/app.js"', entry)
                self.assertIn('"/cgi-bin/luci/istore_test/home/v1/layout/"', entry)
                app = output.read("luci-static/quickstart-test/app.js").decode()
                self.assertIn('"luci-static/quickstart-test/onboarding.js"', app)
                self.assertNotIn('"luci-static/quickstart/onboarding.js"', app)
            proxy = (root / "istore_test_backend.lua").read_text()
            self.assertIn("local sid, sdat = get_session()", proxy)
            self.assertIn('local ISTOREOS_PORT = 3039', proxy)
            self.assertIn('"/cgi-bin/luci/istore/", 1', proxy)
            self.assertIn("测试版", (root / "main.htm").read_text())


if __name__ == "__main__":
    unittest.main()
