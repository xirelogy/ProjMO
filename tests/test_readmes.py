"""Check the shared examples and links with python3 tests/test_readmes.py."""

import re
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]


class ReadmeTranslations(unittest.TestCase):
    def test_simplified_chinese(self):
        english = (ROOT / "README.md").read_text(encoding="utf-8")
        chinese = (ROOT / "README.zh-CN.md").read_text(encoding="utf-8")
        self.assertIn("[简体中文](README.zh-CN.md)", english)
        self.assertIn("[English](README.md)", chinese)

        def destinations(text, alternate):
            return [url for url in re.findall(r"\]\(([^)]+)\)", text) if url != alternate]

        self.assertCountEqual(
            destinations(english, "README.zh-CN.md"), destinations(chinese, "README.md")
        )
        commands = r"^```sh\n(.*?)^```"
        self.assertEqual(
            re.findall(commands, english, re.MULTILINE | re.DOTALL),
            re.findall(commands, chinese, re.MULTILINE | re.DOTALL),
        )


if __name__ == "__main__":
    unittest.main()
