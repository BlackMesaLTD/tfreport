#!/usr/bin/env python3
"""Unit tests for scripts/diagram_demo.py (tfreport and the Eraser API mocked)."""
from __future__ import annotations

import io
import os
import sys
import tempfile
import unittest
from contextlib import redirect_stderr
from pathlib import Path
from unittest.mock import patch

sys.path.insert(0, os.path.dirname(__file__))

import diagram_demo  # noqa: E402

PNG = b"\x89PNG\r\n\x1a\nfake"
FX = diagram_demo.Fixture("fx", "Fixture", "", Path("plan.json"))

ERASER = """direction right
m_a [label: "a", color: "#bdbdbd"] {
  n_x [label: "x", icon: azure-subnet, color: "#b58900"]
}
m_a --> m_b: input
"""
MERMAID = "flowchart LR\n  m_a -.->|input| m_b\n"


def fake_render(
    tfreport: str, cfg: Path, plan: Path, view: str
) -> diagram_demo.Diagram:
    code = ERASER if cfg.name.startswith("eraser") else MERMAID
    return diagram_demo.Diagram(code, "⚠️ changed in place")


class CheckTests(unittest.TestCase):
    def test_ok(self) -> None:
        self.assertEqual(
            diagram_demo.check(
                "eraser", FX, "overview", diagram_demo.Diagram(ERASER, "")
            ),
            [],
        )
        self.assertEqual(
            diagram_demo.check(
                "mermaid", FX, "overview", diagram_demo.Diagram(MERMAID, "")
            ),
            [],
        )

    def test_empty(self) -> None:
        self.assertIn(
            "empty diagram",
            diagram_demo.check(
                "mermaid", FX, "in_context", diagram_demo.Diagram(" \n", "")
            )[0],
        )

    def test_overview_needs_links(self) -> None:
        errs = diagram_demo.check(
            "eraser",
            FX,
            "overview",
            diagram_demo.Diagram(ERASER.replace(" --> ", " "), ""),
        )
        self.assertIn("no links", errs[0])
        # Other views may legitimately have none.
        self.assertEqual(
            diagram_demo.check(
                "eraser",
                FX,
                "changes_only",
                diagram_demo.Diagram(ERASER.replace(" --> ", " "), ""),
            ),
            [],
        )

    def test_eraser_icon_required(self) -> None:
        errs = diagram_demo.check(
            "eraser",
            FX,
            "overview",
            diagram_demo.Diagram(ERASER.replace("icon: azure-subnet, ", ""), ""),
        )
        self.assertIn("1 of 1 resource nodes have no icon", errs[0])


class MainTests(unittest.TestCase):
    def setUp(self) -> None:
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.out = Path(self.tmp.name) / "out"
        self.summary = Path(self.tmp.name) / "summary.md"
        p = patch.object(diagram_demo, "render_diagram", side_effect=fake_render)
        p.start()
        self.addCleanup(p.stop)

    def run_main(self, *args: str, token: str = "tok") -> int:
        env = {"ERASER_API_TOKEN": token} if token else {}
        with patch.dict(os.environ, env, clear=True), redirect_stderr(io.StringIO()):
            return diagram_demo.main(
                ["--out", str(self.out), "--summary", str(self.summary), *args]
            )

    def test_formats_at_parity(self) -> None:
        self.assertEqual(self.run_main(token=""), 0)
        text = self.summary.read_text()
        n = len(diagram_demo.fixtures()) * len(diagram_demo.VIEWS)
        mermaid, eraser = text.split("## Plan diagrams — Eraser")
        self.assertEqual(mermaid.count("<details><summary>"), n)
        # Each Eraser view nests its code in a second <details>.
        self.assertEqual(
            eraser.count("<details><summary>") - eraser.count("<summary>Eraser code"), n
        )
        self.assertEqual(mermaid.count("### "), eraser.count("### "))
        self.assertEqual(len(list(self.out.glob("*/*.mmd"))), n)
        self.assertEqual(len(list(self.out.glob("*/*.eraser"))), n)

    def test_render_needs_token(self) -> None:
        self.assertEqual(self.run_main("--render", "png", token=""), 2)

    def test_render_png(self) -> None:
        with patch.object(
            diagram_demo.eraser_render, "render", return_value=(PNG, {})
        ) as r:
            self.assertEqual(self.run_main("--format", "eraser", "--render", "png"), 0)
        self.assertEqual(
            r.call_count, len(diagram_demo.fixtures()) * len(diagram_demo.VIEWS)
        )
        self.assertTrue(all(p.read_bytes() == PNG for p in self.out.glob("*/*.png")))

    def test_render_public(self) -> None:
        meta = {"imageUrl": "https://img/x.png", "fileUrl": "https://app/x"}
        with patch.object(
            diagram_demo.eraser_render, "render", return_value=(None, meta)
        ) as r, patch.object(diagram_demo, "fetch_png") as fetch:
            self.assertEqual(
                self.run_main(
                    "--format", "eraser", "--render", "public", "--run-label", "abc1234"
                ),
                0,
            )
        _, kwargs = r.call_args
        self.assertTrue(kwargs["public_image_url"])
        self.assertTrue(kwargs["create_file"].endswith("(abc1234)"))
        self.assertEqual(fetch.call_count, r.call_count)
        text = self.summary.read_text()
        self.assertIn("![", text)
        self.assertIn("[Open the editable diagram in Eraser](https://app/x)", text)

    def test_fetch_png_https_only(self) -> None:
        with self.assertRaises(diagram_demo.eraser_render.EraserError):
            diagram_demo.fetch_png("file:///etc/passwd", Path(self.tmp.name) / "x.png")

    def test_api_error_fails_run(self) -> None:
        err = diagram_demo.eraser_render.EraserError(500, "boom")
        with patch.object(diagram_demo.eraser_render, "render", side_effect=err):
            self.assertEqual(self.run_main("--format", "eraser", "--render", "png"), 1)


if __name__ == "__main__":
    unittest.main()
