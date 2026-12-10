#!/usr/bin/env python3
"""Upgrade the cwclock-cli agent deployments to the version just released.

Runs on a tag pipeline only (after the release job). For each project of
ci/cli/upgrades.json:
  * clones the infrastructure repository;
  * sets the role's version variable ("version_key", e.g. cwclock_version) in its
    yaml file ("yaml_path", the role's defaults/main.yml) to the released
    version, keeping the line's quoting and trailing comment (the key must
    already be there: a missing key is an error, not something to append);
  * never downgrades: an older tag rerun leaves a newer version in place;
  * commits and pushes (re-cloning and retrying when the push is rejected
    because someone pushed in between).

Environment:
  CI_COMMIT_TAG   the released tag (v1.2.3 -> 1.2.3, the docker image tag
                  goreleaser publishes as {{ .Version }})
  VERSION         only used when CI_COMMIT_TAG is empty (manual run); the
                  repository's VERSION file is never read
  UPGRADE_CONFIG  overrides the config path (default: ci/cli/upgrades.json)
  <cred>          each project's credentials ("user:token"), named by its "cred"
  DRY_RUN         when set, nothing is pushed (the change is shown instead)
  WORK_DIR        where the repositories are cloned (default: /tmp/cwclock-cli-upgrade)

Project fields: git (with $$CREDS), cred, name (clone directory, unique),
yaml_path, version_key, and optionally branch (default: the repository's
default branch).
"""

import json
import os
import re
import shutil
import subprocess
import sys

TAG = os.getenv("CI_COMMIT_TAG", "").strip()
# The tag wins: VERSION is only a fallback for a manual run (never the repo's VERSION file).
VERSION = re.sub(r"^v", "", TAG) if TAG else os.getenv("VERSION", "").strip()
CONFIG = os.getenv("UPGRADE_CONFIG") or "ci/cli/upgrades.json"
DRY_RUN = os.getenv("DRY_RUN", "").lower() not in ("", "0", "false", "no")
WORK_DIR = os.getenv("WORK_DIR", "/tmp/cwclock-cli-upgrade")
PUSH_ATTEMPTS = 3


def fail(msg):
    print(f"upgrade-version: {msg}", file=sys.stderr)
    sys.exit(1)


def redact(text, secret):
    return text.replace(secret, "***") if secret else text


def run(args, cwd=None, secret=None, check=True):
    print("+ " + redact(" ".join(args), secret))
    # Python 3.6 on the runner: no capture_output / text.
    res = subprocess.run(args, cwd=cwd, stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True)
    out = redact((res.stdout or "") + (res.stderr or ""), secret).strip()
    if out:
        print(out)
    if check and res.returncode != 0:
        fail(f"command failed ({res.returncode}): {redact(' '.join(args), secret)}")
    return res


def as_tuple(version):
    return tuple(int(n) for n in re.findall(r"\d+", version))


def set_version(file_path, key):
    """Sets `key: <VERSION>` keeping the quoting and comment of the line.
    Returns the previous value, or None when it was newer (left untouched)."""
    with open(file_path, "r") as f:
        lines = f.read().split("\n")
    pattern = re.compile(rf"^({re.escape(key)}\s*:\s*)([\"']?)([^\"'#\s]*)([\"']?)(\s*(#.*)?)$")
    for i, line in enumerate(lines):
        m = pattern.match(line)
        if not m:
            continue
        current = m.group(3)
        if re.match(r"^\d+(\.\d+)*$", current) and as_tuple(current) > as_tuple(VERSION):
            print(f"{file_path}: {key} is {current}, newer than {VERSION}: left as is")
            return None
        lines[i] = f"{m.group(1)}{m.group(2)}{VERSION}{m.group(4)}{m.group(5)}"
        with open(file_path, "w") as f:
            f.write("\n".join(lines))
        return current
    fail(f"{file_path}: no '{key}:' line to update")


def upgrade_once(project, url, cred):
    name = project["name"]
    repo_dir = os.path.join(WORK_DIR, name)
    shutil.rmtree(repo_dir, ignore_errors=True)
    os.makedirs(WORK_DIR, exist_ok=True)
    clone = ["git", "clone", "--depth", "1"]
    if project.get("branch"):
        clone += ["--branch", project["branch"]]
    run(clone + [url, repo_dir], secret=cred)

    previous = set_version(os.path.join(repo_dir, project["yaml_path"]), project["version_key"])
    if previous is None:
        return True
    run(["git", "add", project["yaml_path"]], cwd=repo_dir)
    if run(["git", "diff", "--cached", "--quiet"], cwd=repo_dir, check=False).returncode == 0:
        print(f"{name}: already at {VERSION}")
        return True
    role = project["yaml_path"].split("/")[1] if project["yaml_path"].startswith("roles/") else name
    run(["git", "-c", "user.name=cwclock-cli-ci", "-c", "user.email=cwclock-cli-ci@noreply.cwcloud.tech",
         "-c", "commit.gpgsign=false", "commit", "-m",
         f"feat({role}): upgrade cwclock-cli {previous} -> {VERSION}"], cwd=repo_dir)
    if DRY_RUN:
        run(["git", "show", "HEAD"], cwd=repo_dir)
        print(f"{name}: DRY_RUN, not pushed")
        return True
    return run(["git", "push", url, "HEAD"], cwd=repo_dir, secret=cred, check=False).returncode == 0


def upgrade(project):
    name = project["name"]
    cred = os.getenv(project.get("cred", ""), "")
    if "$$CREDS" in project["git"] and not cred:
        fail(f"{name}: the {project.get('cred')} variable is not set")
    url = project["git"].replace("$$CREDS", cred)
    print(f"== {name}: {project['yaml_path']} {project['version_key']} -> {VERSION}")
    for attempt in range(1, PUSH_ATTEMPTS + 1):
        if upgrade_once(project, url, cred):
            return
        print(f"{name}: push rejected (attempt {attempt}/{PUSH_ATTEMPTS}), retrying on a fresh clone")
    fail(f"{name}: could not push after {PUSH_ATTEMPTS} attempts")


def main():
    if not re.match(r"^\d+(\.\d+)*$", VERSION):
        fail(f"the version must be a number like 1.2.3 (from CI_COMMIT_TAG or VERSION), got {VERSION!r}")
    if not os.path.isfile(CONFIG):
        fail(f"no {CONFIG}")
    with open(CONFIG, "r") as f:
        projects = json.load(f)
    for p in projects:
        for field in ("git", "name", "yaml_path", "version_key"):
            if not p.get(field):
                fail(f"{p.get('name')}: {field} is required")
    names = [p["name"] for p in projects]
    if len(names) != len(set(names)):
        fail("each project needs a unique name (it is its clone directory)")
    for project in projects:
        upgrade(project)


if __name__ == "__main__":
    main()
