#!/usr/bin/env python3
"""Create and inspect checklist templates in the local company panel."""
from playwright.sync_api import expect


def create_departure_template(page, accept_dialog=True):
    """Use the same form for the native test company and the synthetic browser test."""
    page.locator("#templates-new").click()
    page.locator("#templates-context").select_option("DEPARTURE")
    page.locator("#templates-name").fill("Inspeção de saída")
    page.locator("#templates-target").select_option("ORGANIZATION")
    for n, (label, level) in enumerate([("Luzes", "OPTIONAL"), ("Freios", "CRITICAL"), ("Pneus", "REQUIRED")], start=1):
        if n > 1:
            page.locator("#templates-add").click()
        page.locator(f"#templates-item-{n}").fill(label)
        page.locator(f"#templates-level-{n}").select_option(level)
    page.locator("#templates-mode").select_option("BLOCK")
    page.locator("#templates-hours").fill("12")
    if accept_dialog:
        page.once("dialog", lambda dialog: dialog.accept())
    page.locator("#templates-save").click()
    expect(page.locator("#templates-heading")).to_contain_text("Inspeção de saída")
    expect(page.locator("#templates-summary")).to_contain_text("12 h")
    expect(page.locator("#templates-items > li")).to_have_count(3)
    for n, label in enumerate(["Luzes", "Freios", "Pneus"]):
        expect(page.locator("#templates-items > li").nth(n)).to_contain_text(label)
