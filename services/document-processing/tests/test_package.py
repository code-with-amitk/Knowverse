import unittest

from knowverse_document_processing import __version__


class PackageTests(unittest.TestCase):
    def test_package_version_is_defined(self) -> None:
        self.assertEqual(__version__, "0.0.0")


if __name__ == "__main__":
    unittest.main()
