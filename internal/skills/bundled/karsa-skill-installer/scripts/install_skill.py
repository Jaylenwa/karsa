#!/usr/bin/env python3
"""Install Karsa skills from explicit local or GitHub sources."""

from __future__ import annotations

import argparse
import json
import os
import re
import shutil
import subprocess
import sys
import tarfile
import tempfile
import urllib.parse
import urllib.request
import zipfile
from pathlib import Path


GITHUB_TREE_RE = re.compile(
    r"^https://github\.com/(?P<owner>[^/]+)/(?P<repo>[^/]+)/tree/(?P<ref>[^/]+)/(?P<path>.+)$"
)
GITHUB_BLOB_RE = re.compile(
    r"^https://github\.com/(?P<owner>[^/]+)/(?P<repo>[^/]+)/blob/(?P<ref>[^/]+)/(?P<path>.+)$"
)
VALID_SKILL_NAME_RE = re.compile(r"^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$")


class InstallError(Exception):
    pass


def expand_path(value: str) -> Path:
    return Path(os.path.expandvars(os.path.expanduser(value))).resolve()


def default_dest() -> Path:
    return Path.cwd() / ".karsa" / "skills"


def is_archive(path: Path) -> bool:
    suffixes = "".join(path.suffixes).lower()
    return path.suffix.lower() in {".zip", ".skill", ".tgz"} or suffixes.endswith(".tar.gz")


def is_json_source(value: str) -> bool:
    return value.lower().split("?", 1)[0].endswith(".json")


def parse_repo(value: str) -> tuple[str, str]:
    parts = value.split("/", 1)
    if len(parts) != 2 or not parts[0] or not parts[1]:
        raise InstallError("--repo must use owner/repo format")
    return parts[0], parts[1]


def validate_skill_name(name: str) -> None:
    if not VALID_SKILL_NAME_RE.match(name):
        raise InstallError(f"invalid skill name: {name!r}")


def read_skill_name(skill_dir: Path, fallback: str | None = None) -> str:
    skill_md = skill_dir / "SKILL.md"
    if not skill_md.is_file():
        raise InstallError(f"SKILL.md not found in {skill_dir}")

    in_frontmatter = False
    for raw_line in skill_md.read_text(encoding="utf-8").splitlines():
        line = raw_line.strip()
        if line == "---":
            if not in_frontmatter:
                in_frontmatter = True
                continue
            break
        if in_frontmatter and line.startswith("name:"):
            name = line.split(":", 1)[1].strip().strip("'\"")
            if name:
                validate_skill_name(name)
                return name

    name = fallback or skill_dir.name
    validate_skill_name(name)
    return name


def ensure_dest(dest: Path) -> None:
    dest.mkdir(parents=True, exist_ok=True)


def copy_skill(skill_dir: Path, dest: Path, name: str | None, overwrite: bool) -> Path:
    if not skill_dir.is_dir():
        raise InstallError(f"skill source is not a directory: {skill_dir}")
    skill_name = name or read_skill_name(skill_dir, skill_dir.name)
    validate_skill_name(skill_name)

    target = dest / skill_name
    if target.exists():
        if not overwrite:
            raise InstallError(f"destination already exists: {target}")
        shutil.rmtree(target)

    ensure_dest(dest)
    shutil.copytree(skill_dir, target, ignore=shutil.ignore_patterns(".git", "__pycache__", ".DS_Store"))
    read_skill_name(target, skill_name)
    return target


def discover_skill_dirs(root: Path) -> list[Path]:
    if (root / "SKILL.md").is_file():
        return [root]
    if not root.is_dir():
        return []
    return sorted(path for path in root.iterdir() if path.is_dir() and (path / "SKILL.md").is_file())


def safe_extract_zip(archive: Path, target: Path) -> None:
    with zipfile.ZipFile(archive) as zf:
        for member in zf.infolist():
            member_path = target / member.filename
            if not member_path.resolve().is_relative_to(target.resolve()):
                raise InstallError(f"archive path escapes target: {member.filename}")
        zf.extractall(target)


def safe_extract_tar(archive: Path, target: Path) -> None:
    with tarfile.open(archive) as tf:
        for member in tf.getmembers():
            if member.issym() or member.islnk():
                raise InstallError(f"archive link entries are not supported: {member.name}")
            member_path = target / member.name
            if not member_path.resolve().is_relative_to(target.resolve()):
                raise InstallError(f"archive path escapes target: {member.name}")
        tf.extractall(target)


def extract_archive(archive: Path, workdir: Path) -> Path:
    target = workdir / "archive"
    target.mkdir(parents=True, exist_ok=True)
    suffixes = "".join(archive.suffixes).lower()
    if archive.suffix.lower() in {".zip", ".skill"}:
        safe_extract_zip(archive, target)
    elif suffixes.endswith(".tar.gz") or archive.suffix.lower() == ".tgz":
        safe_extract_tar(archive, target)
    else:
        raise InstallError(f"unsupported archive format: {archive}")
    return target


def parse_github_url(url: str) -> tuple[str, str, str, str]:
    match = GITHUB_TREE_RE.match(url) or GITHUB_BLOB_RE.match(url)
    if not match:
        raise InstallError("GitHub URL must be a /tree/<ref>/<path> or /blob/<ref>/<path> URL")
    parts = match.groupdict()
    return parts["owner"], parts["repo"], parts["ref"], parts["path"].strip("/")


def download_github_archive(owner: str, repo: str, ref: str, workdir: Path) -> Path:
    archive = workdir / "repo.zip"
    url = f"https://github.com/{owner}/{repo}/archive/refs/heads/{urllib.parse.quote(ref)}.zip"
    try:
        urllib.request.urlretrieve(url, archive)
        return archive
    except Exception:
        pass

    url = f"https://github.com/{owner}/{repo}/archive/{urllib.parse.quote(ref)}.zip"
    try:
        urllib.request.urlretrieve(url, archive)
        return archive
    except Exception as exc:
        raise InstallError(f"failed to download GitHub archive for {owner}/{repo}@{ref}: {exc}") from exc


def fetch_github_path(owner: str, repo: str, ref: str, path: str, workdir: Path) -> Path:
    archive_error: Exception | None = None
    try:
        archive = download_github_archive(owner, repo, ref, workdir)
        extracted = extract_archive(archive, workdir)
        roots = [child for child in extracted.iterdir() if child.is_dir()]
        if not roots:
            raise InstallError("downloaded archive did not contain a repository root")
        source = roots[0] / path
        if not source.exists():
            raise InstallError(f"path not found in archive: {path}")
        return source
    except Exception as exc:
        archive_error = exc

    checkout = workdir / f"checkout-{owner}-{repo}"
    commands = [
        ["git", "clone", "--depth", "1", "--branch", ref, f"https://github.com/{owner}/{repo}.git", str(checkout)],
        ["git", "clone", "--depth", "1", "--branch", ref, f"git@github.com:{owner}/{repo}.git", str(checkout)],
    ]
    last_error = archive_error
    for command in commands:
        try:
            subprocess.run(command, check=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
            source = checkout / path
            if not source.exists():
                raise InstallError(f"path not found in repository: {path}")
            return source
        except Exception as exc:
            last_error = exc
            if checkout.exists():
                shutil.rmtree(checkout)
    raise InstallError(f"failed to fetch GitHub source: {last_error}") from last_error


def index_entries(index: dict) -> list[dict]:
    entries = index.get("skills", index)
    if isinstance(entries, list):
        return [item for item in entries if isinstance(item, dict) and item.get("name")]
    if isinstance(entries, dict):
        result = []
        for name, value in entries.items():
            if isinstance(value, dict):
                item = dict(value)
                item.setdefault("name", name)
                result.append(item)
        return result
    return []


def list_from_root(root: Path, dest: Path) -> list[tuple[str, bool]]:
    skills = []
    for skill_dir in discover_skill_dirs(root):
        skill_name = read_skill_name(skill_dir, skill_dir.name)
        skills.append((skill_name, (dest / skill_name).exists()))
    return sorted(skills)


def print_skill_list(source_label: str, skills: list[tuple[str, bool]]) -> None:
    print(f"Skills from {source_label}:")
    if not skills:
        print("(none found)")
        return
    for index, (name, installed) in enumerate(skills, start=1):
        suffix = " (already installed)" if installed else ""
        print(f"{index}. {name}{suffix}")


def list_skills(args: argparse.Namespace, dest: Path, workdir: Path) -> None:
    if args.source:
        source_path = expand_path(args.source)
        if source_path.is_file() and is_json_source(str(source_path)):
            entries = index_entries(load_index(source_path))
            skills = [(item["name"], (dest / item["name"]).exists()) for item in entries]
            print_skill_list(str(source_path), sorted(skills))
            return
        root = extract_archive(source_path, workdir) if source_path.is_file() and is_archive(source_path) else source_path
        print_skill_list(str(source_path), list_from_root(root, dest))
        return

    if args.url:
        if is_json_source(args.url):
            entries = index_entries(load_index(args.url))
            skills = [(item["name"], (dest / item["name"]).exists()) for item in entries]
            print_skill_list(args.url, sorted(skills))
            return
        owner, repo_name, ref, github_path = parse_github_url(args.url)
        root = fetch_github_path(owner, repo_name, ref, github_path, workdir)
        print_skill_list(args.url, list_from_root(root, dest))
        return

    if args.repo:
        owner, repo_name = parse_repo(args.repo)
        paths = args.path or ["."]
        listed: list[tuple[str, bool]] = []
        for github_path in paths:
            root = fetch_github_path(owner, repo_name, args.ref, github_path.strip("/"), workdir)
            listed.extend(list_from_root(root, dest))
        print_skill_list(f"{args.repo}@{args.ref}", sorted(set(listed)))
        return

    raise InstallError("Karsa has no default skill registry; provide --source, --url, or --repo to list skills")


def install_from_args(args: argparse.Namespace, dest: Path, workdir: Path) -> list[Path]:
    source = args.source
    url = args.url
    repo = args.repo
    paths = args.path

    if args.index_skill:
        index_source = url or source
        if not index_source:
            raise InstallError("--index-skill requires --source or --url pointing to an index")
        index = load_index(expand_path(index_source) if source else index_source)
        index_url, index_repo, index_path = resolve_index_entry(index, args.index_skill)
        source = index_url if index_url and not index_url.startswith("http") else None
        url = index_url if index_url and index_url.startswith("http") else None
        repo = index_repo
        paths = [index_path] if index_path else []

    installed: list[Path] = []
    if source:
        source_path = expand_path(source)
        root = extract_archive(source_path, workdir) if source_path.is_file() and is_archive(source_path) else source_path
        installed.extend(install_from_root(root, dest, args.name, args.overwrite))
    elif url:
        if is_json_source(url):
            raise InstallError("JSON indexes require --index-skill")
        owner, repo_name, ref, github_path = parse_github_url(url)
        root = fetch_github_path(owner, repo_name, ref, github_path, workdir)
        installed.extend(install_from_root(root, dest, args.name, args.overwrite))
    elif repo:
        if not paths:
            raise InstallError("--repo requires at least one --path")
        if args.name and len(paths) != 1:
            raise InstallError("--name can only be used when installing one skill")
        owner, repo_name = parse_repo(repo)
        for github_path in paths:
            root = fetch_github_path(owner, repo_name, args.ref, github_path.strip("/"), workdir)
            installed.extend(install_from_root(root, dest, args.name, args.overwrite))
    else:
        raise InstallError("provide --source, --url, or --repo with --path")

    return installed


def install_from_root(root: Path, dest: Path, name: str | None, overwrite: bool) -> list[Path]:
    skills = discover_skill_dirs(root)
    if not skills:
        raise InstallError(f"no skill directories found under {root}")
    if name and len(skills) != 1:
        raise InstallError("--name can only be used when installing one skill")
    return [copy_skill(skill, dest, name, overwrite) for skill in skills]


def load_index(source: Path | str) -> dict:
    if isinstance(source, Path):
        text = source.read_text(encoding="utf-8")
    else:
        with urllib.request.urlopen(source) as response:
            text = response.read().decode("utf-8")
    data = json.loads(text)
    if not isinstance(data, dict):
        raise InstallError("index must be a JSON object")
    return data


def resolve_index_entry(index: dict, skill: str) -> tuple[str | None, str | None, str | None]:
    entries = index.get("skills", index)
    if isinstance(entries, list):
        match = next((item for item in entries if isinstance(item, dict) and item.get("name") == skill), None)
    elif isinstance(entries, dict):
        match = entries.get(skill)
    else:
        match = None
    if not isinstance(match, dict):
        raise InstallError(f"skill not found in index: {skill}")
    return match.get("source") or match.get("url"), match.get("repo"), match.get("path")


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description="Install Karsa skills from explicit sources.")
    parser.add_argument("--source", help="Local skill directory, parent directory, archive, or local JSON index.")
    parser.add_argument("--url", help="GitHub tree/blob URL or remote JSON index URL.")
    parser.add_argument("--repo", help="GitHub owner/repo.")
    parser.add_argument("--path", action="append", default=[], help="Path to a skill inside --repo. Repeat to install multiple.")
    parser.add_argument("--index-skill", help="Skill name to resolve from a JSON index source.")
    parser.add_argument("--ref", default="main", help="Git ref for --repo installs. Default: main.")
    parser.add_argument("--dest", default=str(default_dest()), help="Destination skills directory. Default: .karsa/skills")
    parser.add_argument("--name", help="Override destination folder name for a single skill.")
    parser.add_argument("--list", action="store_true", help="List skills available from the explicit source.")
    parser.add_argument("--overwrite", action="store_true", help="Replace an existing installed skill.")
    return parser


def main() -> int:
    args = build_parser().parse_args()
    dest = expand_path(args.dest)

    try:
        with tempfile.TemporaryDirectory(prefix="karsa-skill-install-") as tmp:
            workdir = Path(tmp)
            if args.list:
                list_skills(args, dest, workdir)
                return 0
            installed = install_from_args(args, dest, workdir)
            for target in installed:
                print(f"installed {target.name} -> {target}")
            return 0
    except InstallError as exc:
        print(f"error: {exc}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
