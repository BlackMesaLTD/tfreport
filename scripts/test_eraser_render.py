#!/usr/bin/env python3
"""Unit tests for scripts/eraser_render.py (mocked urllib, no network)."""
from __future__ import annotations

import io
import json
import os
import sys
import tempfile
import unittest
import urllib.error
from contextlib import redirect_stderr, redirect_stdout
from unittest.mock import MagicMock, patch

sys.path.insert(0, os.path.dirname(__file__))

import eraser_render  # noqa: E402

PNG = b"\x89PNG\r\n\x1a\nfake"


def response(body: bytes, ctype: str) -> MagicMock:
    m = MagicMock()
    m.__enter__ = MagicMock(return_value=m)
    m.__exit__ = MagicMock(return_value=False)
    m.read = MagicMock(return_value=body)
    m.headers = {"Content-Type": ctype}
    return m


class RenderTests(unittest.TestCase):
    def test_request_shape_and_auth(self) -> None:
        captured: dict = {}

        def fake(req, timeout):
            captured["url"] = req.full_url
            captured["auth"] = req.get_header("Authorization")
            captured["body"] = json.loads(req.data)
            return response(PNG, "image/png")

        with patch("urllib.request.urlopen", side_effect=fake):
            img, meta = eraser_render.render("a > b", "TOK", png=True)
        self.assertEqual(img, PNG)
        self.assertEqual(meta, {})
        self.assertEqual(captured["url"], eraser_render.API_URL)
        self.assertEqual(captured["auth"], "Bearer TOK")
        el = captured["body"]["elements"][0]
        self.assertEqual((el["type"], el["diagramType"], el["code"]), ("diagram", "cloud-architecture-diagram", "a > b"))
        self.assertTrue(captured["body"]["returnImageAsFile"])
        self.assertNotIn("fileOptions", captured["body"])

    def test_public_url_and_file_in_one_call(self) -> None:
        payload = json.dumps({"imageUrl": "https://img/x.png", "fileUrl": "https://app.eraser.io/f/1"}).encode()
        with patch("urllib.request.urlopen", return_value=response(payload, "application/json")) as m:
            img, meta = eraser_render.render("a", "TOK", create_file="demo", public_image_url=True)
        self.assertIsNone(img)
        body = json.loads(m.call_args[0][0].data)
        self.assertEqual(body["urlSettings"], {"access": "public"})
        self.assertEqual(body["fileOptions"]["title"], "demo")
        self.assertEqual(m.call_count, 1)
        self.assertEqual(meta["imageUrl"], "https://img/x.png")

    def test_no_public_url_unless_asked(self) -> None:
        body = eraser_render.build_request("a", png=True, create_file=None, theme="light")
        self.assertNotIn("urlSettings", body)

    def test_create_file_returns_link(self) -> None:
        payload = json.dumps({"createEraserFileUrl": "https://app.eraser.io/new/x"}).encode()
        with patch("urllib.request.urlopen", return_value=response(payload, "application/json")) as m:
            img, meta = eraser_render.render("a", "TOK", create_file="PR 1")
        self.assertIsNone(img)
        self.assertEqual(meta["createEraserFileUrl"], "https://app.eraser.io/new/x")
        body = json.loads(m.call_args[0][0].data)
        self.assertEqual(body["fileOptions"], {"create": True, "title": "PR 1"})
        self.assertNotIn("returnImageAsFile", body)

    def test_http_error_has_no_token(self) -> None:
        err = urllib.error.HTTPError(eraser_render.API_URL, 403, "Forbidden", {}, io.BytesIO(b'{"error":"bad token"}'))
        with patch("urllib.request.urlopen", side_effect=err):
            with self.assertRaises(eraser_render.EraserError) as ctx:
                eraser_render.render("a", "SECRET-TOKEN", png=True)
        self.assertEqual(ctx.exception.status, 403)
        self.assertNotIn("SECRET-TOKEN", str(ctx.exception))

    def test_unexpected_body(self) -> None:
        with patch("urllib.request.urlopen", return_value=response(b"<html>", "text/html")):
            with self.assertRaises(eraser_render.EraserError):
                eraser_render.render("a", "T", png=True)


class CLITests(unittest.TestCase):
    def setUp(self) -> None:
        self.tmp = tempfile.mkdtemp()
        self.code = os.path.join(self.tmp, "d.eraser")
        with open(self.code, "w") as f:
            f.write("a > b\n")

    def run_main(self, argv: list[str], env: dict) -> tuple[int, str, str]:
        out, err = io.StringIO(), io.StringIO()
        with patch.dict(os.environ, env, clear=False), redirect_stdout(out), redirect_stderr(err):
            rc = eraser_render.main(argv)
        return rc, out.getvalue(), err.getvalue()

    def test_missing_token(self) -> None:
        with patch.dict(os.environ, {}, clear=True):
            rc, _, err = self.run_main(["render", "--code", self.code, "--png", "x.png"], {})
        self.assertEqual(rc, 2)
        self.assertIn("ERASER_API_TOKEN", err)

    def test_png_written(self) -> None:
        out_png = os.path.join(self.tmp, "o.png")
        with patch("urllib.request.urlopen", return_value=response(PNG, "image/png")):
            rc, _, _ = self.run_main(["render", "--code", self.code, "--png", out_png], {"ERASER_API_TOKEN": "T"})
        self.assertEqual(rc, 0)
        with open(out_png, "rb") as f:
            self.assertEqual(f.read(), PNG)

    def test_api_error_exit_code(self) -> None:
        err = urllib.error.HTTPError(eraser_render.API_URL, 500, "boom", {}, io.BytesIO(b""))
        with patch("urllib.request.urlopen", side_effect=err):
            rc, _, msg = self.run_main(["render", "--code", self.code, "--png", "x.png"], {"ERASER_API_TOKEN": "T"})
        self.assertEqual(rc, 3)
        self.assertIn("500", msg)

    def test_cli_prints_json_links(self) -> None:
        payload = json.dumps({"imageUrl": "https://img/x.png", "fileUrl": "https://app.eraser.io/f/1"}).encode()
        with patch("urllib.request.urlopen", return_value=response(payload, "application/json")):
            rc, out, _ = self.run_main(["render", "--code", self.code, "--public-image-url", "--create-file", "t"],
                                       {"ERASER_API_TOKEN": "T"})
        self.assertEqual(rc, 0)
        self.assertEqual(json.loads(out), {"imageUrl": "https://img/x.png", "fileUrl": "https://app.eraser.io/f/1"})

    def test_cli_missing_image_url_fails(self) -> None:
        with patch("urllib.request.urlopen", return_value=response(b'{"fileUrl":"x"}', "application/json")):
            rc, _, err = self.run_main(["render", "--code", self.code, "--public-image-url"], {"ERASER_API_TOKEN": "T"})
        self.assertEqual(rc, 3)
        self.assertIn("imageUrl", err)

    def test_nothing_to_do(self) -> None:
        rc, _, _ = self.run_main(["render", "--code", self.code], {"ERASER_API_TOKEN": "T"})
        self.assertEqual(rc, 2)


if __name__ == "__main__":
    unittest.main()
