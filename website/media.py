"""Offline demo library. Only files named in the reviewed catalog are exported."""

import html
import json
import re
import shutil
from pathlib import Path

ROOT = Path(__file__).resolve().parent
DEMOS = ROOT.parent / "demos"
KINDS = {
    "linux": "Linux replay",
    "fixture": "Test fixture",
    "hardware": "Hardware replay",
    "local": "Local replay",
    "illustrated": "Illustrated example",
}
E = html.escape


def catalog():
    entries = {}
    for demo in json.loads((DEMOS / "catalog.json").read_text()):
        name = demo["id"]
        if not re.fullmatch("[a-z0-9-]+", name) or name in entries:
            raise ValueError(f"Invalid demo name {name}")
        entries[name] = demo
    return entries


VIDEOS = catalog()
ASSETS = {"demos/catalog.json", "demos/README.md"} | {
    f"demos/{name}.{ext}" for name in VIDEOS for ext in ("jpg", "mp4", "vtt", "cast")
}
FIGURES = {
    "figures/" + p.name for p in (ROOT / "pages/figures").glob("*.svg")
    if re.fullmatch(r"[a-z0-9-]+\.svg", p.name)
}


def export(destination, route):
    for folder, files in ((ROOT.parent, ASSETS), (ROOT / "pages", FIGURES)):
        for filename in sorted(files):
            source = folder / filename
            if source.is_symlink() or not source.resolve().is_relative_to(folder):
                raise ValueError(f"Expected local asset {filename}")
            target = destination / filename
            target.parent.mkdir(exist_ok=True, parents=True)
            if filename == "demos/README.md":
                # The offline bundle contains the handbook but no checkout or test scripts.
                text = re.sub(r" · \[Source\]\(\.\./([^)]+)\)", r" · Checkout source `\1`",
                              source.read_text())
                text = re.sub(r"\]\(\.\./website/pages/([a-z0-9-]+)\.md\)",
                              lambda m: "](../" + route(m[1]) + "index.md)", text)
                target.write_text(text)
            else:
                shutil.copyfile(source, target)


def player(demo, home, link=""):
    path = home + "demos/" + demo["id"]
    title = E(demo["title"])
    rows = (DEMOS / (demo["id"] + ".cast")).read_text().splitlines()[1:]
    events = json.dumps([json.loads(row) for row in rows]).replace("<", r"\u003c")
    cues = E(json.dumps([[seconds(step["at"]), step["note"]] for step in demo["steps"]]))
    return f'''<div class="replay"><video controls preload="none" playsinline width="1280" height="720"
        data-notes="{cues}" data-duration="{seconds(demo['duration'])}"
        aria-label="{title}" poster="{path}.jpg" src="{path}.mp4">
        <a href="{path}.mp4">Open the video</a></video>
        <div class="current-note" hidden></div>
        <div class="downloads" role="group" aria-label="{title} resources">{link}
        <a href="{path}.mp4" download>MP4</a>
        <a href="{path}.vtt" download>Captions</a>
        <a href="{path}.cast" download>Terminal recording</a></div>
        <details class="terminal-replay" hidden><summary>Play the terminal session</summary>
        <div>Recorded shell output. Setup omitted and IDs shortened. Playback runs locally and executes no commands.</div>
        <pre tabindex="0" aria-label="{title} terminal output"></pre>
        <div class="cast-controls"><button type="button">Play</button>
        <input type="range" aria-label="Terminal playback position" min="0" step="any" value="0">
        <output></output></div><script type="application/json">{events}</script></details></div>'''


def seconds(stamp):
    minutes, remainder = map(int, stamp.split(":"))
    return 60 * minutes + remainder


def chapter(step):
    return f'''<li>
        <button type="button" class="seek" data-seconds="{seconds(step["at"])}"
          aria-label="Go to {E(step['at'])}, {E(step['title'])}">{E(step['at'])}</button>
        <strong>{E(step['title'])}</strong>
        <pre><code>{E(step['command'])}</code></pre>
        <div class="result">Result</div><pre><code>{E(step['output'])}</code></pre>
        <p>{E(step['note'])}</p></li>'''


def card(demo, home, guide=None):
    name = demo["id"]
    title = E(demo["title"])
    source = E(demo.get("capture") or KINDS[demo["kind"]])
    length = E(demo["duration"])
    transcript = "".join(chapter(s) for s in demo["steps"])
    link = (f'<a href="{guide}">Full guide</a>' if guide
            else f'<a href="{home}docs/demos/index.html#demo-{name}">Demo library</a>')
    return f'''<details class="clip" id="demo-{name}">
        <summary><span class="play" aria-hidden="true"></span>
        <span><strong>{title}</strong><small>{source} · {length}</small></span></summary>
        <div class="screen">{player(demo, home, link)}
        <details class="transcript" id="transcript-{name}"><summary>Read transcript</summary>
        <ol>{transcript}</ol></details></div></details>'''


def library(home, guide_url):
    groups = {}
    for d in VIDEOS.values():
        groups.setdefault(d["group"], []).append(d)
    out = ['''<div class="demo-search" hidden><label for="filter">Filter demos</label>
        <input type="search" id="filter" placeholder="Try Python, GPU or reports">
        <output for="filter" aria-live="polite"></output></div>''']
    for group, videos in groups.items():
        anchor = re.sub("[^a-z0-9]+", "-", group.lower())
        out.append(f'<section class="collection"><h2 id="{anchor}">{E(group)}</h2>')
        for demo in videos:
            out.append('<div class="entry">' + card(demo, home, guide_url(demo["guide"]))
                       + '<p>' + E(demo["summary"]) + '</p></div>')
        out.append("</section>")
    return "".join(out)
