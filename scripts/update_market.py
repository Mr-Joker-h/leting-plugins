#!/usr/bin/env python3
"""Update the monorepo root leting-market.json for one released plugin.

Reads plugins/<slug>/manifest.json, inspects dist/ archives for the three
supported platforms, and inserts/replaces the matching version entry.
"""

from __future__ import annotations

import argparse
import base64
import datetime
import hashlib
import json
import os
import pathlib
import re

PLATFORMS = (("linux", "amd64"), ("linux", "arm64"), ("windows", "amd64"))
SEMVER_RE = re.compile(r"^\d{1,6}\.\d{1,6}\.\d{1,6}$")
MAX_ICON_BYTES = 64 << 10


def semver_key(value: str) -> tuple[int, ...]:
    return tuple(int(part) for part in value.split("."))


def compute_assets(dist: pathlib.Path, binary_name: str, version: str, repo: str, tag: str) -> dict:
    assets = {}
    for goos, goarch in PLATFORMS:
        archive = f"{binary_name}_{version}_{goos}_{goarch}.tar.gz"
        path = dist / archive
        if not path.is_file():
            raise SystemExit(f"missing release archive: {path}")
        raw = path.read_bytes()
        if not raw or len(raw) > 100 * 1024 * 1024:
            raise SystemExit(f"invalid archive size for {archive}")
        digest = hashlib.sha256(raw).hexdigest()
        if len(digest) != 64:
            raise SystemExit(f"invalid sha256 for {archive}")
        assets[f"{goos}/{goarch}"] = {
            "url": f"https://github.com/{repo}/releases/download/{tag}/{archive}",
            "size": len(raw),
            "sha256": digest,
        }
    return assets


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--slug", required=True, help="plugin directory name under plugins/")
    parser.add_argument("--tag", required=True, help="release tag, e.g. scraper-v1.0.3")
    parser.add_argument("--dist", default="dist", help="directory containing built archives")
    parser.add_argument(
        "--repo",
        default=os.environ.get("GITHUB_REPOSITORY", "Mr-Joker-h/leting-plugins"),
        help="owner/repo that hosts the release assets",
    )
    parser.add_argument("--notes", default=os.environ.get("RELEASE_NOTES", ""))
    args = parser.parse_args()

    root = pathlib.Path(__file__).resolve().parent.parent
    plugin_dir = root / "plugins" / args.slug
    manifest_path = plugin_dir / "manifest.json"
    if not manifest_path.is_file():
        raise SystemExit(f"manifest not found: {manifest_path}")
    manifest = json.loads(manifest_path.read_text(encoding="utf-8"))

    prefix = f"{args.slug}-v"
    if not args.tag.startswith(prefix):
        raise SystemExit(f"tag {args.tag} must start with {prefix}")
    version = args.tag[len(prefix):]
    if not SEMVER_RE.match(version):
        raise SystemExit(f"invalid version in tag: {args.tag}")
    if manifest.get("version") != version:
        raise SystemExit(
            f"manifest version {manifest.get('version')} does not match tag {args.tag}"
        )

    market_path = root / "leting-market.json"
    doc = json.loads(market_path.read_text(encoding="utf-8"))
    if doc.get("schemaVersion") != 1:
        raise SystemExit("unsupported leting-market.json schemaVersion")

    plugins = doc.setdefault("plugins", [])
    plugin = next((item for item in plugins if item.get("id") == manifest.get("id")), None)
    if plugin is None:
        raise SystemExit(
            f"plugin {manifest.get('id')} is not registered in leting-market.json"
        )
    if str(plugin.get("repo", "")).lower() != args.repo.lower():
        raise SystemExit(
            f"market entry repo {plugin.get('repo')} does not match release repo {args.repo}"
        )

    dist = root / args.dist if not pathlib.Path(args.dist).is_absolute() else pathlib.Path(args.dist)
    assets = compute_assets(dist, manifest["binaryName"], version, args.repo, args.tag)
    now = datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
    entry = {
        "version": version,
        "minHostVersion": manifest.get("minHostVersion", "0.1.1"),
        "apiVersion": manifest.get("apiVersion", 1),
        "releasedAt": now,
        "notes": args.notes.strip() or f"{manifest.get('name', manifest.get('id'))} {args.tag}",
        "assets": assets,
    }
    versions = [v for v in plugin.get("versions", []) if v.get("version") != version]
    versions.append(entry)
    versions.sort(key=lambda v: semver_key(str(v.get("version", "0.0.0"))), reverse=True)
    plugin["versions"] = versions[:50]
    plugin["repo"] = args.repo
    plugin["name"] = manifest.get("name", plugin.get("name", ""))
    plugin["summary"] = manifest.get("description", plugin.get("summary", ""))
    plugin["description"] = manifest.get("description", plugin.get("description", ""))
    plugin["author"] = manifest.get("author", plugin.get("author", ""))
    plugin["capabilities"] = manifest.get("capabilities", plugin.get("capabilities", []))
    icon_path = plugin_dir / "web" / "icon.svg"
    if icon_path.is_file():
        icon_raw = icon_path.read_bytes()
        if not icon_raw or len(icon_raw) > MAX_ICON_BYTES:
            raise SystemExit(f"invalid icon size: {icon_path}")
        plugin["icon"] = (
            "data:image/svg+xml;base64," + base64.b64encode(icon_raw).decode("ascii")
        )
    doc["schemaVersion"] = 1
    doc["generatedAt"] = now

    market_path.write_text(
        json.dumps(doc, ensure_ascii=False, indent=2) + "\n",
        encoding="utf-8",
        newline="\n",
    )
    print(f"updated {market_path.name} for {manifest['id']} {version}")


if __name__ == "__main__":
    main()
