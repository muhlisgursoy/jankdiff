"""Exercise a generated demo directly from disk. Requires Python Playwright and Chrome."""
import argparse
from pathlib import Path
from playwright.sync_api import sync_playwright, expect


def check(page, path):
    errors = []
    page.on("pageerror", lambda exc: errors.append(str(exc)))
    page.on("console", lambda msg: errors.append(msg.text) if msg.type == "error" else None)
    page.on("request", lambda req: errors.append(req.url[:120])
            if not req.url.startswith(("file:", "data:", "blob:")) else None)
    page.context.set_offline(True)
    page.goto(path.resolve().as_uri())
    page.set_default_timeout(5000)
    assert page.get_by_role("heading", name="Checkout drawer").is_visible()
    assert "recalcStickySummary" in page.locator("#evidence").inner_text()
    assert "Final frames match" in page.locator("#endpoint").inner_text()
    page.locator("#events").click()
    assert "transform" in page.locator("#eventList").inner_text()
    page.locator("#eventList button").first.click()
    assert not page.locator("#motion").is_visible()
    page.locator("#track").focus()
    page.keyboard.press("f")
    assert "Flicker" in page.locator(".issue[aria-pressed=true]").inner_text()
    page.keyboard.press("2")
    pane = page.locator("#mixed").bounding_box()
    page.mouse.click(pane["x"] + pane["width"]*.3, pane["y"] + 20)
    assert abs(int(page.locator("#mix").input_value())-30) < 2
    page.keyboard.press("3")
    assert page.locator("#mix").is_visible()
    page.keyboard.press("4")
    assert page.locator("#heat").is_visible()
    assert page.evaluate("document.getElementById('heat').width") == 960
    page.keyboard.press("1")
    page.keyboard.press("End")
    assert "0.00%" in page.locator("#readout").inner_text()
    page.keyboard.press("Home")
    page.keyboard.press("Space")
    expect(page.locator("#track")).not_to_have_attribute("aria-valuenow", "0")
    page.keyboard.press("Space")
    page.locator("#plus").click()
    assert page.locator("#reset").inner_text() == "125%"
    page.keyboard.press("0")
    assert page.locator("#reset").inner_text() == "100%"
    page.locator("#theme").click()
    assert page.locator("html.light").count() == 1
    page.locator("#theme").click()
    with page.expect_download() as event:
        page.locator("#save").click()
    assert event.value.path().read_bytes().startswith(b"\x89PNG")
    for w, h in [(1440, 920), (1024, 768), (390, 844), (320, 640)]:
        page.set_viewport_size({"width": w, "height": h})
        assert page.evaluate("document.documentElement.scrollWidth <= innerWidth"), w
    assert not errors, errors
    print("Offline viewer passed, including PNG download, keyboard, wipe and four viewports.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("report", nargs="?", type=Path, default=Path("jankdiff-out/report.html"))
    args = parser.parse_args()
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(channel="chrome")
        check(browser.new_page(), args.report)
        browser.close()
