import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent


class UiConfigTests(unittest.TestCase):
    def test_config_defaults(self):
        # tools/ui-deploy.sh 和 tools/ui-test.sh 按行改写这两项，格式要保持不变
        text = (ROOT / "ui" / "logic" / "config.js").read_text(encoding="utf-8")
        self.assertIn('\nvar backendUrl = "http://127.0.0.1:7700";\n', text)
        self.assertIn('\nvar showFps = false;\n', text)


if __name__ == "__main__":
    unittest.main()
