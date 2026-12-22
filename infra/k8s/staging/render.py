#!/usr/bin/env python3
"""Render staging manifests without substituting pod shell variables.

The render environment is an operator-owned file outside Git (mode 600). Only
declared ${NAME} placeholders are replaced; shell variables such as
$POSTGRES_USER inside probe commands are left intact.

Every image must be pinned by digest. The API and worker images come from the
release that runs (STAGING_RELEASE_STATE, a copy of the agent's current.json or
a release manifest): a digest kept in the operator file would roll them back.
"""
import json
import os
import re
import sys

RELEASE_IMAGES = {"API_IMAGE": "api", "WORKER_IMAGE": "worker"}
# Built on the host and never pushed, so no registry digest exists.
LOCAL_IMAGES = ("PRIVATE_STORAGE_IMAGE",)
PINNED = re.compile(r"\S+@sha256:[0-9a-f]{64}")
PLACEHOLDER = re.compile(r"\$\{([A-Z0-9_]+)\}")


def load_env(path):
    env = {}
    with open(path, encoding="utf-8") as handle:
        for line in handle:
            line = line.strip()
            if not line or "=" not in line:
                continue
            key, value = line.split("=", 1)
            if len(value) >= 2 and value[0] == value[-1] and value[0] in "'\"":
                value = value[1:-1]
            env[key] = value
    return env


def pin_images(env, used):
    release = [name for name in RELEASE_IMAGES if name in used]
    if release:
        state = os.environ.get("STAGING_RELEASE_STATE", "")
        if not state:
            sys.exit(f"STAGING_RELEASE_STATE must point to the running release for {', '.join(release)}")
        with open(state, encoding="utf-8") as handle:
            images = json.load(handle)["images"]
        env.update({name: images[RELEASE_IMAGES[name]] for name in release})
    for name in sorted(n for n in used if n.endswith("_IMAGE")):
        if PINNED.fullmatch(env[name]):
            continue
        if name not in LOCAL_IMAGES:
            sys.exit(f"{name} needs a sha256 digest")
        print(f"warning: {name} is a local image without a digest", file=sys.stderr)


def main():
    env_path = os.environ.get("STAGING_RENDER_ENV", "")
    if not env_path:
        sys.exit("STAGING_RENDER_ENV must point to the operator render file")
    env = load_env(env_path)
    documents = []
    texts = {}
    for path in sys.argv[1:]:
        with open(path, encoding="utf-8") as handle:
            texts[path] = handle.read()
    used = set().union(*(PLACEHOLDER.findall(text) for text in texts.values()))
    pin_images(env, {name for name in used if name in env or name in RELEASE_IMAGES})
    for path, text in texts.items():
        missing = sorted(set(PLACEHOLDER.findall(text)) - set(env))
        if missing:
            sys.exit(f"{path}: missing render values: {', '.join(missing)}")
        documents.append(PLACEHOLDER.sub(lambda m: env[m.group(1)], text))
    sys.stdout.write("\n---\n".join(documents))


if __name__ == "__main__":
    main()
