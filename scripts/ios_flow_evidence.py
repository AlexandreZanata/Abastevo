#!/usr/bin/env python3
"""Trace Android screens to Swift entry points, related XCTest results and manual acceptance.

The files come from the parity register (docs/ios/parity.md). The output is a Markdown review aid. A related test result never certifies a whole screen.
Use an immutable revision in both the checkout and the Xcode job.
"""

import argparse
import json
import re
import subprocess
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
IOS = ROOT / "iosApp"
TESTS = IOS / "Tests/AnpFuelCoreTests"
ANDROID = ROOT / "app/src/main/kotlin"

REGISTER = ROOT / "docs/ios/parity-register.json"


def test_results(log):
    """Deduplicate Xcode's serial and parallel output. Preserve any failure after a retry."""
    rows = {}
    for line in log.splitlines():
        match = re.search(r"Test [Cc]ase '([^']+)' (passed|failed|skipped)\b", line)
        if match:
            label, result = match.groups()
            parts = re.split(r"[. ]+", label.strip("-[]()"))
            if len(parts) >= 2:
                suite, method = parts[-2:]
                rows.setdefault(suite, {}).setdefault(method, set()).add(result)
    return rows


def matrix():
    screens = {p.stem.removesuffix("Screen"): p for p in ANDROID.rglob("*Screen.kt")}
    flows, missing = {}, set()
    for unit in json.loads(REGISTER.read_text(encoding="utf-8"))["units"].values():
        paths = [path for name in unit.get("ios", []) for path in sorted((IOS / "Sources").glob(f"{name}.swift")) or [IOS / f"Sources/{name}.swift"]]
        tests = [TESTS / f"{suite}Tests.swift" for suite in unit.get("suites", [])]
        for path in paths + tests:
            if not path.is_file():
                raise ValueError(f"missing source {path.name}")
        for screen in unit.get("screens", []):
            if screen in flows or screen in missing:
                raise ValueError(f"duplicate flow {screen}")
            if paths:
                flows[screen] = (paths, tests, unit["acceptance"])
            else:
                missing.add(screen)
    return screens, flows, missing


def outcomes(results, files):
    if not files:
        return "Sem suíte específica mapeada"
    names = {name for f in files for name in re.findall(r"class (\w+)\s*:\s*XCTestCase", f.read_text())}
    cases = [state for suite in names for state in results.get(suite, {}).values()]
    if not cases:
        return "Sem execução identificada"
    passed = sum(state == {"passed"} for state in cases)
    failed = sum("failed" in state for state in cases)
    skipped = sum("skipped" in state for state in cases)
    return f"Sucesso {passed} · Falha {failed} · Ignorados {skipped}"


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--log", type=Path)
    parser.add_argument("--tested-revision")
    args = parser.parse_args()
    revision = subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=ROOT, text=True).strip()
    if args.log and args.tested_revision != revision:
        parser.error("Provide the exact full revision from the simulator run for this checkout")
    results = test_results(args.log.read_text(errors="replace") if args.log else "")
    screens, flows, missing = matrix()

    def link(path):
        return f"[{path.stem}](https://github.com/AlexandreZanata/Abastevo/blob/{revision}/{path.relative_to(ROOT)})"

    print("# Abastevo para iOS · roteiro de equivalência\n")
    print(f"Revisão `{revision}`. {len(screens.keys() & flows.keys())} de {len(screens)} telas Android "
          "com nome Screen.kt têm uma referência em Swift. Há fluxos adicionais em diálogos, serviços e widgets.\n")
    print("Os resultados contam métodos das suítes relacionadas. Uma suíte pode aparecer em várias linhas. "
          "O vínculo entre arquivos e a passagem de testes não comprovam equivalência visual ou funcionamento em produção. "
          "A última coluna lista validações que exigem evidência própria.\n")
    print("| Android | Swift | Suítes | Resultado associado | Validação de ponta a ponta |")
    print("|---|---|---|---|---|")
    for key in sorted(set(screens) | set(flows)):
        paths, tests, acceptance = flows.get(key, ([], [], "Ainda não existe no iPhone" if key in missing else "Mapear os fluxos da tela"))
        android = link(screens[key]) if key in screens else f"{key} ausente"
        print(f"| {android} | {', '.join(map(link, paths)) or 'Sem vínculo'} | {', '.join(map(link, tests)) or '—'} "
              f"| {outcomes(results, tests)} | {acceptance} |")
    print("\n## Testes de interface\n")
    for method, states in sorted(results.get("FirstLaunchUITests", {}).items()):
        print(f"- {method} · {', '.join(sorted(states))}")
    if not results.get("FirstLaunchUITests"):
        print("Sem execução identificada.")


if __name__ == "__main__":
    main()
