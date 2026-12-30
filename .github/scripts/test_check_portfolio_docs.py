from pathlib import Path
from tempfile import TemporaryDirectory
import unittest

from check_portfolio_docs import check_readme, REPOSITORY


class CheckPortfolioDocsTest(unittest.TestCase):
    def setUp(self):
        directory = TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)
        self.portfolio = self.root / "master"
        self.develop = self.root / "develop"
        self.portfolio.mkdir()
        self.develop.mkdir()
        (self.portfolio / "LICENSE").write_text("license", encoding="utf-8")
        (self.develop / "go.mod").write_text("module sample", encoding="utf-8")
        (self.develop / "docs").mkdir()
        (self.develop / "docs" / "guide.md").write_text("# Guide", encoding="utf-8")
        self.content = (
            "# Cloud Efficiency Engine\n\n"
            f"[Implementation](https://github.com{REPOSITORY}/tree/develop)\n"
            f"[Guide](https://github.com{REPOSITORY}/blob/develop/docs/guide.md)\n"
            "[License](LICENSE)\n"
            "| Item | Value |\n| --- | ---: |\n| CPU | 100m |\n"
            "```sh\necho 'not a link](example)'\n```\n"
        )

    def check(self, text=None):
        (self.portfolio / "README.md").write_text(text if text is not None else self.content,
                                                  encoding="utf-8")
        return check_readme(self.portfolio, self.develop)

    def test_valid_landing_page(self):
        self.assertEqual(self.check(), (3, 1, 2))

    def test_missing_implementation_file(self):
        with self.assertRaisesRegex(ValueError, "missing link target"):
            self.check(self.content.replace("guide.md", "missing.md"))

    def test_missing_license_link(self):
        with self.assertRaisesRegex(ValueError, "link to the local LICENSE"):
            self.check(self.content.replace("[License](LICENSE)\n", ""))

    def test_missing_local_asset(self):
        with self.assertRaisesRegex(ValueError, "missing link target"):
            self.check(self.content.replace("(LICENSE)", "(missing.md)"))

    def test_wrong_file_type(self):
        with self.assertRaisesRegex(ValueError, "expected directory"):
            self.check(self.content.replace("/blob/develop/docs/guide.md",
                                            "/tree/develop/docs/guide.md"))

    def test_path_escape(self):
        (self.root / "outside.txt").write_text("outside", encoding="utf-8")
        with self.assertRaisesRegex(ValueError, "outside its checkout"):
            self.check(self.content + "[Outside](%2E%2E/outside.txt)\n")

    def test_unclosed_fence(self):
        with self.assertRaisesRegex(ValueError, "unclosed fenced"):
            self.check(self.content + "```go\nfmt.Println()\n")

    def test_bad_table_columns(self):
        with self.assertRaisesRegex(ValueError, "columns differ"):
            self.check(self.content.replace("| CPU | 100m |", "| CPU |"))

    def test_bad_inline_link(self):
        with self.assertRaisesRegex(ValueError, "malformed"):
            self.check(self.content + "[Missing close](guide.md\n")

    def test_external_links_not_fetched(self):
        self.assertEqual(self.check(self.content + "[External](https://example.invalid/)\n"),
                         (3, 1, 2))


if __name__ == "__main__":
    unittest.main()
