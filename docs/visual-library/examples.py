"""Print current component examples as Markdown. Run from any directory."""
from pathlib import Path
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[2]


def example(serial):
    result = subprocess.run(
        [sys.executable, "-B", str(ROOT / "scripts/visual_library"), "show", serial],
        cwd=ROOT, capture_output=True, text=True, encoding="utf-8",
    )
    if result.returncode:
        raise SystemExit(result.stderr.strip())
    location = result.stderr.strip()
    extension = location.rsplit(":", 1)[0].rsplit(".", 1)[-1]
    language = {"kt": "kotlin", "ts": "typescript", "mjs": "javascript", "go": "gohtml"}.get(extension, extension)
    fence = "```"
    while fence in result.stdout:
        fence += "`"
    return f"## {location}\n\n{fence}{language}\n{result.stdout}{fence}\n"


if __name__ == "__main__":
    for serial in sys.argv[1:] or ["AV-001329", "AV-005069", "AV-009509"]:
        print(example(serial))
