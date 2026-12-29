#!/usr/bin/env python3
"""Embed plugins/<slug>/web/icon.svg into root leting-market.json as a data URI.

The market index requires an inline SVG/PNG data URI (decoded size <= 64KB).
Run this after adding or updating a plugin's web/icon.svg and after registering
the plugin metadata entry in leting-market.json.
"""

from __future__ import annotations

import argparse
import base64
import json
import pathlib

MAX_ICON_BYTES = 64 << 10


def svg_to_data_uri(svg_path: pathlib.Path) -> str:
    raw = svg_path.read_bytes()
    if not raw:
        raise SystemExit(f"icon is empty: {svg_path}")
    if len(raw) > MAX_ICON_BYTES:
        raise SystemExit(f"icon exceeds 64KB: {svg_path}")
    return "data:image/svg+xml;base64," + base64.b64encode(raw).decode("ascii")


def set_icon(plugin: dict, icon: str) -> None:
    if "icon" in plugin:
        plugin["icon"] = icon
        return
    rebuilt: dict = {}
    inserted = False
    for key, value in plugin.items():
        if key == "repo" and not inserted:
            rebuilt["icon"] = icon
            inserted = True
        rebuilt[key] = value
    if not inserted:
        rebuilt["icon"] = icon
    plugin.clear()
    plugin.update(rebuilt)


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--slug", required=True, help="plugin directory name under plugins/")
    args = parser.parse_args()

    root = pathlib.Path(__file__).resolve().parent.parent
    plugin_dir = root / "plugins" / args.slug
    manifest_path = plugin_dir / "manifest.json"
    if not manifest_path.is_file():
        raise SystemExit(f"manifest not found: {manifest_path}")
    icon_path = plugin_dir / "web" / "icon.svg"
    if not icon_path.is_file():
        raise SystemExit(f"icon not found: {icon_path}")

    manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
    icon = svg_to_data_uri(icon_path)

    market_path = root / "leting-market.json"
    doc = json.loads(market_path.read_text(encoding="utf-8"))
    plugin = next(
        (item for item in doc.get("plugins", []) if item.get("id") == manifest.get("id")),
        None,
    )
    if plugin is None:
        raise SystemExit(f"plugin {manifest.get('id')} is not registered in leting-market.json")
    set_icon(plugin, icon)

    market_path.write_text(
        json.dumps(doc, ensure_ascii=False, indent=2) + "\n",
        encoding="utf-8",
        newline="\n",
    )
    print(f"embedded icon for {manifest['id']} from {icon_path.relative_to(root)}")


if __name__ == "__main__":
    main()
