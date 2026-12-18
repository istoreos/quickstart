import importlib.util
import io
from pathlib import Path
import tarfile
import tempfile
import unittest

spec = importlib.util.spec_from_file_location('storage_package_review', Path(__file__).with_name('storage-package-review.py'))
review = importlib.util.module_from_spec(spec)
spec.loader.exec_module(review)


def archive(entries):
    stream = io.BytesIO()
    with tarfile.open(fileobj=stream, mode='w:gz') as tar:
        for name, data in entries:
            entry = tarfile.TarInfo(name)
            entry.size = len(data)
            tar.addfile(entry, io.BytesIO(data))
    return stream.getvalue()


class PackageInspectionTests(unittest.TestCase):
    def test_normalized_duplicate_members_are_rejected(self):
        with self.assertRaisesRegex(AssertionError, 'duplicate'):
            review.members(archive([('usr/sbin/quickstart', b'first'), ('./usr/sbin/quickstart', b'shadow')]))

    def test_absolute_and_parent_paths_are_never_extracted(self):
        for name in ['/usr/sbin/quickstart', '../outside', 'usr/../../outside']:
            with self.subTest(name=name), self.assertRaises(AssertionError):
                review.members(archive([(name, b'untrusted')]))

    def test_real_nested_tar_ipk_is_read_without_extracting_paths(self):
        control = archive([('./control', b'Package: example\nVersion: 1-r1\nArchitecture: x86_64\n')])
        data = archive([('./usr/sbin/example', b'candidate bytes')])
        with tempfile.TemporaryDirectory(prefix='qs-ipk-inspection-') as directory:
            root = Path(directory)
            file = root / 'example.ipk'
            file.write_bytes(archive([('debian-binary', b'2.0\n'), ('control.tar.gz', control), ('data.tar.gz', data)]))
            fields, _, files = review.unpack(file)
            self.assertEqual(fields['Package'], 'example')
            self.assertEqual(files, {'usr/sbin/example': b'candidate bytes'})
            self.assertEqual({p.name for p in root.iterdir()}, {'example.ipk'})


if __name__ == '__main__':
    unittest.main()
