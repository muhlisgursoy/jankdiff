"""Record actual paints from a demo report into the README GIF. Run from the repo root."""
import subprocess
import tempfile
from pathlib import Path

from playwright.sync_api import sync_playwright


def record(page, folder):
    page.goto(Path("docs/index.html").resolve().as_uri())
    page.mouse.move(0, 0)
    n = 0

    def shot(script, copies=1):
        nonlocal n
        page.evaluate(script)
        page.evaluate("Promise.all([$('a').decode(),$('b').decode()])")
        page.evaluate("new Promise(resolve => requestAnimationFrame(()=>resolve()))")
        data = page.screenshot()
        for _ in range(copies):
            (folder / f"{n:04d}.png").write_bytes(data)
            n += 1

    # Freeze each finding long enough to read. The timestamps stay visible.
    shot("view(0);jump(issues.findIndex(f=>f.type==='long_frame'))", 18)
    shot("seek(duration)", 10)
    for ms in range(0, 530, 28):
        shot(f"seek({ms})")
    shot("jump(issues.findIndex(f=>f.type==='flicker'))", 13)
    shot("seek(730)", 5)
    shot("jump(issues.findIndex(f=>f.type==='layout'))", 12)
    shot("view(3)", 12)
    for i in range(18, 92, 5):
        shot(f"view(1);mix({i})")
    shot("view(0);jump(issues.findIndex(f=>f.type==='long_frame'))", 16)
    for ms in range(1180, 1500, 38):
        shot(f"seek({ms})")
    shot("seek(duration)", 19)


def social(page):
    page.goto(Path("docs/index.html").resolve().as_uri())
    values = page.evaluate("""() => {
      const f = issues.find(f=>f.type==='flicker');
      const l = issues.find(f=>f.type==='layout');
      const slow = issues.find(f=>f.type==='long_frame');
      const p = timeline[at(slow.t_ms)];
      return {
        images: [source(p.base),source(p.candidate)],
        findings: (f.end_ms-f.t_ms)+' ms flash    /    '+signed(l.value)+' CLS    /    '+slow.value.toFixed(1)+' ms frame',
        final: pct(summary.final_pct)+' final change'
      }
    }""")
    page.set_viewport_size({"width": 1280, "height": 640})
    page.goto(Path("scripts/social.html").resolve().as_uri())
    page.evaluate("""async data => {
      document.querySelector('#total').textContent = data.findings;
      document.querySelector('#final').textContent = data.final;
      await Promise.all(Array.from(document.images, (img,i) => {
        img.src=data.images[i]; return img.decode();
      }));
    }""", values)
    page.screenshot(path="docs/social.png")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as temp, sync_playwright() as p:
        browser = p.chromium.launch(channel="chrome")
        record(browser.new_page(viewport={"width": 1230, "height": 854}), Path(temp))
        social(browser.new_page())
        browser.close()
        subprocess.run(["ffmpeg", "-v", "error", "-y", "-framerate", "12", "-i",
                        str(Path(temp) / "%04d.png"), "-filter_complex",
                        "split[a][b];[a]palettegen=stats_mode=diff[p];[b][p]paletteuse=dither=bayer:bayer_scale=4",
                        "-loop", "0", "docs/preview.gif"], check=True)
