#!/usr/bin/env python3
"""Validate LeTing plugin manifests and market indexes against contract v1.

No third-party dependencies; safe to run locally and in GitHub Actions CI.
"""

from __future__ import annotations

import argparse
import base64
import json
import pathlib
import re
import sys

SEMVER = re.compile(r"^\d{1,6}\.\d{1,6}\.\d{1,6}$")
PLUGIN_ID = re.compile(r"^[a-z0-9][a-z0-9._-]{2,63}$")
BINARY_NAME = re.compile(r"^[A-Za-z0-9._-]{1,64}$")
TOKEN_NAME = re.compile(r"^[a-z0-9][a-z0-9._-]{0,99}$")
EVENT_NAME = re.compile(r"^[a-z][a-z0-9._-]{0,99}$")
REPO_NAME = re.compile(r"^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9._-]{1,100}$")
SHA256 = re.compile(r"^[0-9a-f]{64}$")
GITHUB_RELEASE_URL = re.compile(
    r"^https://github\.com/([^/]+/[^/]+)/releases/download/([^/]+)/([^/]+)$"
)
DATA_URI = re.compile(r"^data:image/(svg\+xml|png);base64,([A-Za-z0-9+/=\s]+)$")

PERMISSIONS = {
    "books.read", "books.write", "novels.read", "novels.write",
    "authors.read", "authors.write", "narrators.read", "narrators.write",
    "covers.write", "classifications.read", "config.own", "ui.serve",
}
CAPABILITIES = {"scraper", "ai"}
AUTHZ = {"admin", "bookEditor", "contentEditor", "authenticated"}
SLOTS = {
    "admin.settings.tab", "admin.settings.usage", "admin.nav.extra",
    "book.detail.scrape", "book.edit.scrape", "book.edit.classification",
    "novel.detail.scrape", "novel.edit.scrape", "novel.edit.classification",
    "author.detail.panel", "narrator.detail.panel",
}
KNOWN_MANIFEST_KEYS = {
    "schemaVersion", "id", "name", "version", "apiVersion", "description",
    "author", "homepage", "license", "minHostVersion", "binaryName",
    "capabilities", "provides", "consumes", "events", "permissions",
    "configSchema", "ui",
}
PLATFORMS = {"linux/amd64", "linux/arm64", "windows/amd64"}
MAX_INDEX_BYTES = 1 << 20
MAX_ASSET_BYTES = 100 << 20


def fail(errors: list[str], message: str) -> None:
    errors.append(message)


def is_int(value: object) -> bool:
    return isinstance(value, int) and not isinstance(value, bool)


def validate_manifest_doc(doc: object, label: str, check_files: bool, base_dir: pathlib.Path | None) -> list[str]:
    errors: list[str] = []
    if not isinstance(doc, dict):
        return [f"{label}: manifest must be a JSON object"]

    for key in doc:
        if key not in KNOWN_MANIFEST_KEYS and not key.startswith("x-"):
            fail(errors, f"{label}: unknown manifest field {key!r}")

    if doc.get("schemaVersion") != 1:
        fail(errors, f"{label}: schemaVersion must be 1")
    if doc.get("apiVersion") != 1:
        fail(errors, f"{label}: apiVersion must be 1")
    pid = doc.get("id")
    if not isinstance(pid, str) or not PLUGIN_ID.match(pid):
        fail(errors, f"{label}: invalid id {pid!r}")
    name = doc.get("name")
    if not isinstance(name, str) or not name.strip() or len(name) > 100:
        fail(errors, f"{label}: invalid name")
    version = doc.get("version")
    if not isinstance(version, str) or not SEMVER.match(version):
        fail(errors, f"{label}: version must be x.y.z")
    min_host = doc.get("minHostVersion")
    if min_host is not None and (not isinstance(min_host, str) or not SEMVER.match(min_host)):
        fail(errors, f"{label}: minHostVersion must be x.y.z")
    binary = doc.get("binaryName")
    if not isinstance(binary, str) or not BINARY_NAME.match(binary):
        fail(errors, f"{label}: invalid binaryName {binary!r}")
    for key, limit in (("description", 4000), ("author", 120), ("license", 120), ("homepage", 500)):
        val = doc.get(key)
        if val is not None and (not isinstance(val, str) or len(val) > limit):
            fail(errors, f"{label}: invalid {key}")
    homepage = doc.get("homepage")
    if isinstance(homepage, str) and homepage and not homepage.startswith(("http://", "https://")):
        fail(errors, f"{label}: homepage must be http(s) URL")

    caps = doc.get("capabilities", [])
    if not isinstance(caps, list) or any(c not in CAPABILITIES for c in caps):
        fail(errors, f"{label}: invalid capabilities")
    for key in ("provides", "consumes"):
        vals = doc.get(key, [])
        if not isinstance(vals, list) or len(vals) > 64 or any(not isinstance(v, str) or not TOKEN_NAME.match(v) for v in vals):
            fail(errors, f"{label}: invalid {key}")

    events = doc.get("events")
    if events is not None:
        if not isinstance(events, dict) or set(events) - {"subscribe"}:
            fail(errors, f"{label}: invalid events block")
        else:
            subscribe = events.get("subscribe", [])
            if not isinstance(subscribe, list) or len(subscribe) > 100 or any(
                not isinstance(ev, str) or not EVENT_NAME.match(ev) for ev in subscribe
            ):
                fail(errors, f"{label}: invalid events.subscribe")

    perms = doc.get("permissions")
    if not isinstance(perms, list):
        fail(errors, f"{label}: permissions must be an array")
        perms = []
    else:
        if len(set(perms)) != len(perms):
            fail(errors, f"{label}: duplicate permissions")
        for perm in perms:
            if perm not in PERMISSIONS:
                fail(errors, f"{label}: unknown permission {perm!r}")

    schema = doc.get("configSchema")
    if schema is not None:
        if not isinstance(schema, dict):
            fail(errors, f"{label}: configSchema must be an object")
        else:
            props = schema.get("properties", {})
            if not isinstance(props, dict):
                fail(errors, f"{label}: configSchema.properties must be an object")
            else:
                for pname, prop in props.items():
                    if not isinstance(prop, dict):
                        fail(errors, f"{label}: configSchema property {pname} must be object")
                    elif prop.get("type") not in {"object", "string", "integer", "number", "boolean"}:
                        fail(errors, f"{label}: configSchema property {pname} has unsupported type")

    ui = doc.get("ui")
    if ui is not None:
        if not isinstance(ui, dict):
            fail(errors, f"{label}: ui must be an object")
        else:
            slots = ui.get("slots", [])
            if not isinstance(slots, list) or len(slots) > 50:
                fail(errors, f"{label}: invalid ui.slots")
                slots = []
            for slot in slots:
                if not isinstance(slot, dict):
                    fail(errors, f"{label}: invalid ui slot entry")
                    continue
                slot_name = slot.get("slot")
                if slot_name not in SLOTS:
                    fail(errors, f"{label}: unknown slot {slot_name!r}")
                if slot.get("authz") not in AUTHZ:
                    fail(errors, f"{label}: slot {slot.get('id')!r} invalid authz")
                if not isinstance(slot.get("title"), str) or not slot.get("title"):
                    fail(errors, f"{label}: slot {slot.get('id')!r} missing title")
                if not isinstance(slot.get("id"), str) or not re.match(r"^[A-Za-z0-9._-]{1,64}$", slot.get("id", "")):
                    fail(errors, f"{label}: invalid slot id")
                stype = slot.get("type")
                if stype == "schema":
                    if not isinstance(slot.get("schema"), str) or not slot.get("schema"):
                        fail(errors, f"{label}: schema slot {slot.get('id')!r} missing schema")
                elif stype == "iframe":
                    page = slot.get("page")
                    if not isinstance(page, str) or page.startswith("/") or ".." in page or not page.endswith(".html"):
                        fail(errors, f"{label}: iframe slot {slot.get('id')!r} invalid page")
                    elif check_files and base_dir is not None and not (base_dir / "web" / page).is_file():
                        fail(errors, f"{label}: iframe page not found: web/{page}")
                    if "ui.serve" not in perms:
                        fail(errors, f"{label}: iframe slot requires ui.serve permission")
                else:
                    fail(errors, f"{label}: slot {slot.get('id')!r} invalid type {stype!r}")
            pages = ui.get("pages", [])
            if not isinstance(pages, list):
                fail(errors, f"{label}: invalid ui.pages")
                pages = []
            for page in pages:
                if not isinstance(page, dict):
                    fail(errors, f"{label}: invalid ui page entry")
                    continue
                entry = page.get("entry")
                if not isinstance(entry, str) or not entry.startswith("web/") or not entry.endswith(".html") or ".." in entry:
                    fail(errors, f"{label}: page {page.get('id')!r} invalid entry")
                elif check_files and base_dir is not None and not (base_dir / entry).is_file():
                    fail(errors, f"{label}: ui page not found: {entry}")
    return errors


def validate_market_doc(doc: object, market_path: pathlib.Path, repo: str | None, plugins_dir: pathlib.Path | None, check_files: bool) -> list[str]:
    errors: list[str] = []
    if not isinstance(doc, dict):
        return ["market index must be a JSON object"]
    if set(doc) - {"schemaVersion", "generatedAt", "plugins"}:
        fail(errors, "market index has unknown top-level fields")
    if doc.get("schemaVersion") != 1:
        fail(errors, "market index schemaVersion must be 1")
    generated = doc.get("generatedAt")
    if not isinstance(generated, str) or len(generated) > 64:
        fail(errors, "market index generatedAt invalid")
    plugins = doc.get("plugins")
    if not isinstance(plugins, list):
        return errors + ["market index plugins must be an array"]
    if len(plugins) > 100:
        fail(errors, "market index has more than 100 plugins")

    seen_ids: set[str] = set()
    plugin_by_id: dict[str, dict] = {}
    for idx, plugin in enumerate(plugins):
        label = f"market plugin #{idx}"
        if not isinstance(plugin, dict):
            fail(errors, f"{label}: must be an object")
            continue
        pid = plugin.get("id")
        if not isinstance(pid, str) or not PLUGIN_ID.match(pid):
            fail(errors, f"{label}: invalid id {pid!r}")
            continue
        label = f"market plugin {pid}"
        if pid in seen_ids:
            fail(errors, f"{label}: duplicate plugin id")
        seen_ids.add(pid)
        plugin_by_id[pid] = plugin
        name = plugin.get("name")
        if not isinstance(name, str) or not name.strip() or len(name) > 100:
            fail(errors, f"{label}: invalid name")
        for key, limit in (("summary", 500), ("description", 4096), ("author", 120), ("homepage", 500)):
            val = plugin.get(key)
            if not isinstance(val, str) or len(val) > limit:
                fail(errors, f"{label}: invalid {key}")
        if isinstance(plugin.get("homepage"), str) and not plugin["homepage"].startswith(("http://", "https://")):
            fail(errors, f"{label}: homepage must be http(s) URL")
        prepo = plugin.get("repo")
        if not isinstance(prepo, str) or not REPO_NAME.match(prepo):
            fail(errors, f"{label}: invalid repo {prepo!r}")
        elif repo is not None and prepo.lower() != repo.lower():
            fail(errors, f"{label}: repo {prepo} does not match source repo {repo}")
        if repo is not None and isinstance(prepo, str) and prepo.lower() != repo.lower():
            fail(errors, f"{label}: repo must equal source repo")
        tags = plugin.get("tags", [])
        if not isinstance(tags, list) or len(tags) > 20 or any(not isinstance(t, str) or len(t) > 32 for t in tags):
            fail(errors, f"{label}: invalid tags")
        caps = plugin.get("capabilities", [])
        if not isinstance(caps, list) or any(c not in CAPABILITIES for c in caps):
            fail(errors, f"{label}: invalid capabilities")
        icon = plugin.get("icon")
        if icon is not None:
            if not isinstance(icon, str):
                fail(errors, f"{label}: icon must be a string")
            else:
                m = DATA_URI.match(icon)
                if not m:
                    fail(errors, f"{label}: icon must be an inline SVG/PNG data URI")
                else:
                    try:
                        raw = base64.b64decode(m.group(2), validate=False)
                        if len(raw) > 64 << 10:
                            fail(errors, f"{label}: icon exceeds 64KB")
                    except Exception:
                        fail(errors, f"{label}: icon base64 invalid")

        versions = plugin.get("versions")
        if not isinstance(versions, list):
            fail(errors, f"{label}: versions must be an array")
            continue
        if len(versions) > 50:
            fail(errors, f"{label}: more than 50 versions")
        seen_versions: set[str] = set()
        parsed_versions: list[tuple[int, ...]] = []
        for v_idx, ver in enumerate(versions):
            vlabel = f"{label} version #{v_idx}"
            if not isinstance(ver, dict):
                fail(errors, f"{vlabel}: must be an object")
                continue
            version = ver.get("version")
            if not isinstance(version, str) or not SEMVER.match(version):
                fail(errors, f"{vlabel}: invalid version {version!r}")
                continue
            vlabel = f"{label} {version}"
            if version in seen_versions:
                fail(errors, f"{vlabel}: duplicate version")
            seen_versions.add(version)
            parsed_versions.append(tuple(int(x) for x in version.split(".")))
            if ver.get("apiVersion") != 1:
                fail(errors, f"{vlabel}: apiVersion must be 1")
            min_host = ver.get("minHostVersion")
            if not isinstance(min_host, str) or not SEMVER.match(min_host):
                fail(errors, f"{vlabel}: invalid minHostVersion")
            if not isinstance(ver.get("releasedAt"), str) or len(ver.get("releasedAt", "")) > 64:
                fail(errors, f"{vlabel}: invalid releasedAt")
            if not isinstance(ver.get("notes"), str) or len(ver.get("notes", "")) > 4096:
                fail(errors, f"{vlabel}: invalid notes")
            assets = ver.get("assets")
            if not isinstance(assets, dict):
                fail(errors, f"{vlabel}: assets must be an object")
                continue
            if not assets:
                fail(errors, f"{vlabel}: assets must not be empty")
            missing = PLATFORMS - set(assets)
            if missing:
                fail(errors, f"{vlabel}: missing platform assets {sorted(missing)}")
            for platform, asset in assets.items():
                alabel = f"{vlabel} {platform}"
                if platform not in PLATFORMS:
                    fail(errors, f"{alabel}: unsupported platform")
                    continue
                if not isinstance(asset, dict) or set(asset) != {"url", "size", "sha256"}:
                    fail(errors, f"{alabel}: invalid asset object")
                    continue
                url = asset.get("url")
                m = GITHUB_RELEASE_URL.match(url) if isinstance(url, str) else None
                if not m:
                    fail(errors, f"{alabel}: invalid GitHub release URL")
                elif not isinstance(prepo, str) or m.group(1).lower() != prepo.lower():
                    fail(errors, f"{alabel}: asset URL must point to source repo {prepo}")
                size = asset.get("size")
                if not is_int(size) or size <= 0 or size > MAX_ASSET_BYTES:
                    fail(errors, f"{alabel}: invalid size")
                sha = asset.get("sha256")
                if not isinstance(sha, str) or not SHA256.match(sha):
                    fail(errors, f"{alabel}: invalid sha256")
        if parsed_versions != sorted(parsed_versions, reverse=True):
            fail(errors, f"{label}: versions must be sorted by semver descending")

    if plugins_dir is not None:
        if not plugins_dir.is_dir():
            fail(errors, f"plugins dir not found: {plugins_dir}")
        else:
            found: set[str] = set()
            for manifest_path in sorted(plugins_dir.glob("*/manifest.json")):
                try:
                    data = json.loads(manifest_path.read_text(encoding="utf-8"))
                except Exception as exc:
                    fail(errors, f"{manifest_path}: invalid JSON: {exc}")
                    continue
                sub_errors = validate_manifest_doc(data, str(manifest_path), check_files, manifest_path.parent)
                errors.extend(sub_errors)
                if not isinstance(data, dict) or not isinstance(data.get("id"), str):
                    continue
                pid = data["id"]
                found.add(pid)
                market = plugin_by_id.get(pid)
                if market is None:
                    fail(errors, f"{manifest_path}: plugin {pid} is not registered in market index")
                    continue
                if market.get("name") != data.get("name"):
                    fail(errors, f"{manifest_path}: name differs from market index")
                if market.get("description") != data.get("description"):
                    fail(errors, f"{manifest_path}: description differs from market index")
                if market.get("author") != data.get("author"):
                    fail(errors, f"{manifest_path}: author differs from market index")
                if market.get("homepage") != data.get("homepage"):
                    fail(errors, f"{manifest_path}: homepage differs from market index")
                if market.get("capabilities", []) != data.get("capabilities", []):
                    fail(errors, f"{manifest_path}: capabilities differ from market index")
                versions = market.get("versions", [])
                manifest_version = data.get("version")
                if not versions:
                    fail(errors, f"{manifest_path}: market entry has no published versions")
                else:
                    latest = versions[0]
                    if latest.get("version") != manifest_version:
                        fail(errors, f"{manifest_path}: manifest version {manifest_version} != market latest version {latest.get('version')}")
                    if latest.get("minHostVersion") != data.get("minHostVersion"):
                        fail(errors, f"{manifest_path}: minHostVersion differs from market latest version")
                    if latest.get("apiVersion") != data.get("apiVersion"):
                        fail(errors, f"{manifest_path}: apiVersion differs from market latest version")
            for pid in plugin_by_id:
                if pid not in found:
                    fail(errors, f"market plugin {pid} has no matching manifest under {plugins_dir}")

    return errors


def main() -> int:
    parser = argparse.ArgumentParser(description="Validate LeTing plugin contract v1 documents")
    parser.add_argument("--manifest", type=pathlib.Path, help="validate one manifest.json")
    parser.add_argument("--market", type=pathlib.Path, help="validate a leting-market.json")
    parser.add_argument("--plugins-dir", type=pathlib.Path, help="cross-check plugins/*/manifest.json against the market index")
    parser.add_argument("--repo", help="expected market source repository owner/repo")
    parser.add_argument("--no-check-files", action="store_true", help="skip checking referenced web/ files exist")
    args = parser.parse_args()

    if not args.manifest and not args.market:
        parser.error("specify --manifest and/or --market")
    errors: list[str] = []
    checked = 0

    if args.manifest:
        try:
            data = json.loads(args.manifest.read_text(encoding="utf-8"))
        except Exception as exc:
            print(f"ERROR: cannot read manifest {args.manifest}: {exc}", file=sys.stderr)
            return 1
        errors.extend(validate_manifest_doc(data, str(args.manifest), not args.no_check_files, args.manifest.parent))
        checked += 1

    if args.market:
        if not args.market.is_file():
            print(f"ERROR: market index not found: {args.market}", file=sys.stderr)
            return 1
        if args.market.stat().st_size > MAX_INDEX_BYTES:
            print(f"ERROR: market index exceeds {MAX_INDEX_BYTES} bytes", file=sys.stderr)
            return 1
        try:
            data = json.loads(args.market.read_text(encoding="utf-8"))
        except Exception as exc:
            print(f"ERROR: cannot parse market index {args.market}: {exc}", file=sys.stderr)
            return 1
        errors.extend(validate_market_doc(
            data, args.market, args.repo, args.plugins_dir, not args.no_check_files
        ))
        checked += 1

    if errors:
        for err in errors:
            print(f"ERROR: {err}", file=sys.stderr)
        print(f"validation failed: {len(errors)} error(s)", file=sys.stderr)
        return 1
    print(f"validation passed ({checked} document(s))")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
