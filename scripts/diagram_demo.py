#!/usr/bin/env python3
"""Render every diagram fixture in every view, for CI and local testing.

  diagram_demo.py [--tfreport BIN] [--out DIR] [--format mermaid|eraser|both]
                  [--render none|png|public] [--summary FILE]

Fixtures: the kitchen-sink plan (testdata/diagram_azure_plan.json, every
change type) and each scenario under testdata/diagram/scenarios/ (a nested
spoke estate). Views: overview, in_context, changes_only. Both formats run
through the same loop and the same checks, so Mermaid and Eraser stay at
parity.

Writes OUT/<fixture>/<view>.mmd and .eraser. --summary appends a markdown
report with one heading per fixture and one collapsed <details> per view.

Eraser rendering (needs $ERASER_API_TOKEN; ~$0.20 per render):
  --render png     PNG next to each .eraser file — local testing; nothing
                   is published
  --render public  one call per diagram: a permanent PUBLIC image URL plus
                   an editable Eraser file; the image is downloaded and
                   checked. For CI step summaries of synthetic fixtures only.

Checks (exit 1 on failure): every fixture/view renders something; every
overview has links; every Eraser resource node has an icon.
"""
from __future__ import annotations

import argparse
import os
import re
import subprocess
import sys
import tempfile
import urllib.request
from dataclasses import dataclass
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import eraser_render  # noqa: E402 — sibling script, stdlib only

ROOT = Path(__file__).resolve().parent.parent
SCENARIOS = ROOT / "testdata" / "diagram" / "scenarios"
VIEWS = ("overview", "in_context", "changes_only")
EXT = {"mermaid": "mmd", "eraser": "eraser"}
FENCE_RE = re.compile(r"```[a-z]*\n(.*?)```", re.S)
LEGEND_RE = re.compile(r"<sub>(.*?)</sub>", re.S)


@dataclass(frozen=True)
class Fixture:
    slug: str
    title: str
    about: str
    plan: Path


@dataclass(frozen=True)
class Diagram:
    code: str
    legend: str


def fixtures() -> list[Fixture]:
    out = [
        Fixture(
            "kitchen-sink",
            "Kitchen sink — every change type",
            "Flat modules; create, update, delete, replace, import, move and forget in one plan.",
            ROOT / "testdata" / "diagram_azure_plan.json",
        )
    ]
    for d in sorted(p for p in SCENARIOS.iterdir() if p.is_dir()):
        lines = [
            ln[2:]
            for ln in (d / "change.tfvars").read_text().splitlines()
            if ln.startswith("# ")
        ]
        title = lines[0] if lines else d.name
        out.append(Fixture(d.name, title, "\n".join(lines[1:]), d / "plan.json"))
    return out


def write_config(directory: Path, fmt: str) -> Path:
    cfg = directory / f"{fmt}.yml"
    cfg.write_text(
        "presets: [azurerm]\n"
        "output:\n"
        "  targets:\n"
        "    markdown:\n"
        f'      template: \'{{{{ diagram "format" "{fmt}" }}}}\'\n'
    )
    return cfg


def render_diagram(tfreport: str, cfg: Path, plan: Path, view: str) -> Diagram:
    proc = subprocess.run(
        [
            tfreport,
            "-q",
            "-c",
            str(cfg),
            "--plan-file",
            str(plan),
            "--diagram-view",
            view,
            "--target",
            "markdown",
        ],
        capture_output=True,
        text=True,
        check=False,
    )
    if proc.returncode != 0:
        raise SystemExit(
            f"diagram_demo: tfreport failed for {plan} ({view}):\n{proc.stderr}"
        )
    fence = FENCE_RE.search(proc.stdout)
    legend = LEGEND_RE.search(proc.stdout)
    return Diagram(
        fence.group(1) if fence else "", legend.group(1).strip() if legend else ""
    )


def check(fmt: str, fixture: Fixture, view: str, d: Diagram) -> list[str]:
    where = f"{fixture.slug}/{view} ({fmt})"
    if not d.code.strip():
        return [f"{where}: empty diagram"]
    errors = []
    arrow = " --> " if fmt == "eraser" else " -.->"
    if view == "overview" and arrow not in d.code:
        errors.append(f"{where}: no links between modules")
    if fmt == "eraser":
        nodes = [ln for ln in d.code.splitlines() if re.match(r"\s+n_", ln)]
        bare = [ln.strip() for ln in nodes if "icon: " not in ln]
        if bare:
            errors.append(
                f"{where}: {len(bare)} of {len(nodes)} resource nodes have no icon, e.g. {bare[0]}"
            )
    return errors


def fetch_png(url: str, dest: Path) -> None:
    if not url.startswith("https://"):
        raise eraser_render.EraserError(0, f"refusing non-https image URL: {url[:80]}")
    req = urllib.request.Request(url, headers={"User-Agent": "tfreport-diagram-demo"})
    with urllib.request.urlopen(
        req, timeout=eraser_render.TIMEOUT
    ) as resp:  # nosec B310 — https checked above
        data = resp.read()
    if not data.startswith(b"\x89PNG"):
        raise eraser_render.EraserError(0, f"image URL did not return a PNG: {url}")
    dest.write_bytes(data)


def details(summary: str, body: str) -> str:
    return f"<details><summary>{summary}</summary>\n\n{body}\n\n</details>\n"


def main(argv: list[str] | None = None) -> int:
    p = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    p.add_argument(
        "--tfreport", default="./tfreport", help="tfreport binary (default ./tfreport)"
    )
    p.add_argument("--out", default="out/diagrams", help="output directory")
    p.add_argument("--format", choices=("mermaid", "eraser", "both"), default="both")
    p.add_argument(
        "--render",
        choices=("none", "png", "public"),
        default="none",
        help="render Eraser diagrams through the API (see module docstring)",
    )
    p.add_argument(
        "--summary",
        help="append a markdown report to this file (e.g. $GITHUB_STEP_SUMMARY)",
    )
    p.add_argument(
        "--run-label",
        default="",
        help="suffix for Eraser file titles (e.g. a commit SHA)",
    )
    args = p.parse_args(argv)

    formats = ["mermaid", "eraser"] if args.format == "both" else [args.format]
    token = os.environ.get("ERASER_API_TOKEN", "")
    if args.render != "none" and not token:
        print("diagram_demo: --render needs ERASER_API_TOKEN", file=sys.stderr)
        return 2
    out = Path(args.out)
    errors: list[str] = []
    report: list[str] = []

    with tempfile.TemporaryDirectory() as tmp:
        configs = {f: write_config(Path(tmp), f) for f in formats}
        for fmt in formats:
            report.append(f"## Plan diagrams — {fmt.capitalize()}\n")
            for fx in fixtures():
                report.append(f"### {fx.title}\n")
                if fx.about:
                    report.append(
                        "\n".join(f"> {ln}" for ln in fx.about.splitlines()) + "\n"
                    )
                (out / fx.slug).mkdir(parents=True, exist_ok=True)
                for view in VIEWS:
                    d = render_diagram(args.tfreport, configs[fmt], fx.plan, view)
                    errors += check(fmt, fx, view, d)
                    path = out / fx.slug / f"{view}.{EXT[fmt]}"
                    path.write_text(d.code)
                    legend = f"\n\n<sub>{d.legend}</sub>" if d.legend else ""
                    if fmt == "mermaid":
                        report.append(details(view, f"```mermaid\n{d.code}```{legend}"))
                        continue
                    body = ""
                    try:
                        if args.render == "png":
                            img, _ = eraser_render.render(d.code, token, png=True)
                            if img is None:
                                raise eraser_render.EraserError(0, "expected a PNG")
                            path.with_suffix(".png").write_bytes(img)
                            body = f"PNG: `{path.with_suffix('.png')}`\n\n"
                        elif args.render == "public":
                            title = f"tfreport — {fx.slug} / {view}" + (
                                f" ({args.run_label})" if args.run_label else ""
                            )
                            _, meta = eraser_render.render(
                                d.code, token, create_file=title, public_image_url=True
                            )
                            image = meta.get("imageUrl") or ""
                            link = (
                                meta.get("fileUrl")
                                or meta.get("createEraserFileUrl")
                                or ""
                            )
                            if not image:
                                raise eraser_render.EraserError(
                                    0, f"no imageUrl (keys {sorted(meta)})"
                                )
                            fetch_png(image, path.with_suffix(".png"))
                            body = f"![{fx.slug} {view}]({image})\n\n" + (
                                f"[Open the editable diagram in Eraser]({link})\n\n"
                                if link
                                else ""
                            )
                    except eraser_render.EraserError as e:
                        errors.append(f"{fx.slug}/{view} (eraser): {e}")
                    body += details("Eraser code", f"```\n{d.code}```") + legend
                    report.append(details(view, body))
                report.append("")

    if args.summary:
        with open(args.summary, "a", encoding="utf-8") as f:
            f.write("\n".join(report) + "\n")
    for e in errors:
        print(
            (
                f"::error::{e}"
                if os.environ.get("GITHUB_ACTIONS")
                else f"diagram_demo: {e}"
            ),
            file=sys.stderr,
        )
    print(
        f"diagram_demo: wrote {out} ({len(formats)} format(s), {len(fixtures())} fixtures × {len(VIEWS)} views)",
        file=sys.stderr,
    )
    return 1 if errors else 0


if __name__ == "__main__":
    sys.exit(main())
