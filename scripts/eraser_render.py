#!/usr/bin/env python3
"""Eraser render helper for tfreport plan diagrams (stdlib only).

Renders Eraser diagram code (from `tfreport --target eraser`) through the
Eraser API — POST https://app.eraser.io/api/render/elements, diagram type
`cloud-architecture-diagram` — and either saves the PNG or creates an
editable Eraser file and prints its link.

  render     --code FILE [--png OUT] [--create-file TITLE] [--theme light|dark]
             PNG: requested as a file stream (returnImageAsFile) so no
             expiring image URL is ever stored. --create-file asks Eraser to
             create an editable file and prints its URL on stdout.
  icon-sheet --preset FILE...
             Prints Eraser code with one node per icon in the given preset
             JSON files — rendering it checks every icon name still exists.

The API token is read from $ERASER_API_TOKEN (never from argv, never
logged). Exit codes: 0 ok, 2 usage / missing token, 3 API error.

Eraser bills about $0.20 per render on paid plans; callers decide how often
to call this (see .github/action/diagram).
"""
from __future__ import annotations

import argparse
import json
import os
import sys
import urllib.error
import urllib.request

API_URL = "https://app.eraser.io/api/render/elements"
TIMEOUT = 120


class EraserError(Exception):
    """API failure with a status code and a short, token-free message."""

    def __init__(self, status: int, message: str) -> None:
        super().__init__(f"Eraser API error {status}: {message}")
        self.status = status


def build_request(code: str, *, png: bool, create_file: str | None, theme: str) -> dict:
    """Request body for render/elements."""
    body: dict = {
        "elements": [{"type": "diagram", "diagramType": "cloud-architecture-diagram", "code": code}],
        "theme": theme,
        "background": True,
        "imageQuality": 2,
    }
    if png:
        body["returnImageAsFile"] = True
    if create_file:
        body["fileOptions"] = {"create": True, "title": create_file}
    return body


def render(code: str, token: str, *, png: bool = False, create_file: str | None = None,
           theme: str = "light", url: str = API_URL) -> tuple[bytes | None, dict]:
    """Call the API. Returns (png_bytes or None, json_metadata)."""
    req = urllib.request.Request(
        url,
        data=json.dumps(build_request(code, png=png, create_file=create_file, theme=theme)).encode("utf-8"),
        headers={
            "Authorization": f"Bearer {token}",
            "Content-Type": "application/json",
            "Accept": "image/png, application/json",
            "User-Agent": "tfreport-diagram",
        },
        method="POST",
    )
    try:
        with urllib.request.urlopen(req, timeout=TIMEOUT) as resp:
            ctype = resp.headers.get("Content-Type", "") if getattr(resp, "headers", None) else ""
            raw = resp.read()
    except urllib.error.HTTPError as e:
        detail = ""
        try:
            detail = e.read().decode("utf-8", "replace")[:300]
        except Exception:  # noqa: BLE001 — best-effort detail only
            pass
        raise EraserError(e.code, detail or e.reason) from None
    except urllib.error.URLError as e:
        raise EraserError(0, str(e.reason)) from None

    if raw.startswith(b"\x89PNG"):
        return raw, {}
    if "json" in ctype or raw[:1] in (b"{", b"["):
        meta = json.loads(raw.decode("utf-8"))
        return None, meta if isinstance(meta, dict) else {"response": meta}
    raise EraserError(0, f"unexpected response ({ctype or 'no content type'}, {len(raw)} bytes)")


def icon_sheet(preset_paths: list[str]) -> str:
    """Eraser code with one node per preset icon (sorted, deduplicated)."""
    icons: dict[str, str] = {}
    for path in preset_paths:
        with open(path, encoding="utf-8") as f:
            preset = json.load(f)
        for rtype, rp in sorted((preset.get("resources") or {}).items()):
            icon = (rp.get("icon") or {}).get("eraser")
            if icon and icon not in icons.values():
                icons[rtype] = icon
    lines = ["// tfreport icon sheet: one node per preset icon", "direction right"]
    for i, (rtype, icon) in enumerate(sorted(icons.items())):
        lines.append(f'icon_{i} [label: "{rtype}", icon: {icon}]')
    return "\n".join(lines) + "\n"


def main(argv: list[str] | None = None) -> int:
    p = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    sub = p.add_subparsers(dest="cmd", required=True)
    r = sub.add_parser("render", help="render Eraser code through the API")
    r.add_argument("--code", required=True, help="file with Eraser diagram code ('-' = stdin)")
    r.add_argument("--png", help="write the PNG here")
    r.add_argument("--create-file", metavar="TITLE", help="create an editable Eraser file; prints its URL")
    r.add_argument("--theme", choices=("light", "dark"), default="light")
    s = sub.add_parser("icon-sheet", help="print Eraser code covering every preset icon")
    s.add_argument("--preset", nargs="+", required=True)
    args = p.parse_args(argv)

    if args.cmd == "icon-sheet":
        sys.stdout.write(icon_sheet(args.preset))
        return 0

    token = os.environ.get("ERASER_API_TOKEN", "")
    if not token:
        print("eraser_render: ERASER_API_TOKEN is not set", file=sys.stderr)
        return 2
    if not args.png and not args.create_file:
        print("eraser_render: nothing to do — pass --png and/or --create-file", file=sys.stderr)
        return 2
    code = sys.stdin.read() if args.code == "-" else open(args.code, encoding="utf-8").read()
    if not code.strip():
        print("eraser_render: diagram code is empty", file=sys.stderr)
        return 2

    try:
        if args.png:
            img, meta = render(code, token, png=True, theme=args.theme)
            if img is None:
                raise EraserError(0, f"expected a PNG, got JSON keys {sorted(meta)}")
            with open(args.png, "wb") as f:
                f.write(img)
            print(f"eraser_render: wrote {args.png} ({len(img)} bytes)", file=sys.stderr)
        if args.create_file:
            _, meta = render(code, token, create_file=args.create_file, theme=args.theme)
            link = meta.get("createEraserFileUrl") or meta.get("fileUrl") or ""
            if not link:
                raise EraserError(0, f"no file link in response (keys {sorted(meta)})")
            print(link)
    except EraserError as e:
        print(f"eraser_render: {e}", file=sys.stderr)
        return 3
    return 0


if __name__ == "__main__":
    sys.exit(main())
