---
name: karsa-skill-installer
description: Install Karsa skills into .karsa/skills or another explicit Karsa skills directory from user-provided sources such as GitHub URLs, owner/repo plus path, local directories, or skill archives. Use when the user asks to install, import, fetch, add, list, or inspect installable skills for Karsa; do not assume any default upstream registry or Codex/OpenAI skill repository unless the user explicitly provides it.
---

# Karsa Skill Installer

## Overview

Install skills for Karsa from explicit sources. Keep this workflow source-neutral: Karsa can install from any compatible location, and this skill must not default to the Codex/OpenAI skills repository.

## Defaults

- Default install target: project `.karsa/skills` under the current workspace when the user says "this project", "project", or gives no global preference.
- Global install target: `~/.karsa/skills` when the user asks for a user/global install.
- Custom install target: any explicit directory the user names, as long as it is a Karsa skills directory or the user clearly wants that location.
- Default source: none. Ask for or infer a concrete source from the user's request, project config, or a local path.
- Skill shape: `skill-name/SKILL.md`, with optional `scripts/`, `references/`, and `assets/`.

## Workflow

1. Identify the source.
   - GitHub tree/blob URL: use that URL directly.
   - GitHub repo shorthand: collect `owner/repo` and one or more skill paths.
   - Local path: install from a local skill directory, parent directory of skills, `.zip`, `.tar.gz`, `.tgz`, or `.skill` archive.
   - Index file: if the user provides a JSON index URL/path, read it and resolve the requested skill entry.

2. Choose the destination.
   - Use `.karsa/skills` in the current working directory by default for project installs.
   - Use `~/.karsa/skills` only when the user asks for global/user-level install.
   - Use `--dest` for any explicit target.

3. Install with the helper script when available:

```bash
python internal/skills/bundled/karsa-skill-installer/scripts/install_skill.py --url https://github.com/owner/repo/tree/main/path/to/skill --dest .karsa/skills
python internal/skills/bundled/karsa-skill-installer/scripts/install_skill.py --repo owner/repo --path path/to/skill --dest .karsa/skills
python internal/skills/bundled/karsa-skill-installer/scripts/install_skill.py --source ./path/to/skill --dest .karsa/skills
python internal/skills/bundled/karsa-skill-installer/scripts/install_skill.py --source ./skill.skill --dest ~/.karsa/skills
python internal/skills/bundled/karsa-skill-installer/scripts/install_skill.py --source ./skills-dir --dest .karsa/skills --list
```

If the helper script is unavailable in the runtime environment, perform the same steps manually with standard tools.

4. Verify the result.
   - Confirm `<dest>/<skill-name>/SKILL.md` exists.
   - Parse the frontmatter enough to ensure `name` and `description` are present.
   - Tell the user where the skill was installed.
   - Tell the user to restart or reload Karsa if the running process does not auto-refresh skills.

## Source Rules

- Do not say or imply that Karsa skills come from a single official repository.
- Do not default to OpenAI, Codex, or any vendor repository.
- If the user says "install skill X" without a source, first check the current project for a configured index such as `.karsa/skills.json`, `.karsa/skill-sources.json`, or documentation that names a source. If none exists, ask for a source.
- For private repositories, use the user's existing git/GitHub credentials when available. If network access is restricted, request permission before fetching.
- Abort when the destination skill directory already exists unless the user explicitly asks to overwrite.

## Listing Skills

When the user asks what can be installed:

- If they provide an index source, list skills from that source and mark already installed items by checking the destination.
- If they provide a local directory, list immediate subdirectories containing `SKILL.md`.
- If they provide a GitHub repo/path, list child directories containing `SKILL.md` when possible.
- If they provide no source, explain that Karsa has no default registry and ask for a source or index.

Use a concise format:

```text
Skills from <source>:
1. skill-a
2. skill-b (already installed)

Which ones should I install?
```

## Helper Script

`scripts/install_skill.py` supports:

- `--source <local-path-or-archive>` for local directories, parent directories, `.zip`, `.tar.gz`, `.tgz`, and `.skill` archives.
- `--url https://github.com/<owner>/<repo>/tree/<ref>/<path>` for GitHub tree URLs.
- `--repo <owner>/<repo> --path <path/to/skill>` for GitHub repo/path installs.
- `--dest <dir>` to choose `.karsa/skills`, `~/.karsa/skills`, or another Karsa skills directory.
- `--list` to list installable skills from an explicit source without installing.
- `--index-skill <name>` to resolve one skill from a JSON index source.
- `--name <skill-name>` to override the destination folder name for single-skill installs.
- `--overwrite` only when the user explicitly asks to replace an existing install.

All network-backed installs may require approval in restricted environments.
