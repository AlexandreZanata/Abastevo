"""Shared IBGE lookup and official state names for offline preparation."""

import json
from pathlib import Path

CATALOG = (
    Path(__file__).resolve().parents[2]
    / "backend/internal/platform/municipalities/ibge-municipalities.json"
)
CITIES = json.loads(CATALOG.read_text(encoding="utf-8"))
REFERENCE = json.loads(Path(__file__).with_name("reference.json").read_bytes())
STATES = REFERENCE["states"]
