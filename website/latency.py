"""Render the published experiment from measured data, including the no-JS view."""

import html
import json
import shutil
from pathlib import Path

RESULTS = Path(__file__).resolve().parents[1] / "proof/latency/results"
FILES = {f"../../proof/latency/results/{name}.json": f"benchmarks/{name}.json"
         for name in ("cli", "sdk")}
CLIENTS = {
    "after": "BoxMyAgent α.4",
    "podman": "Podman",
    "srt": "Anthropic SRT",
    "before": "BoxMyAgent α.2",
}
TASKS = {
    "python": "Python prints 42",
    "unittest": "Three Python assertions",
    "python-pass": "Python startup",
    "true": "No-op command (true)",
}


def export(destination):
    for target in FILES.values():
        path = destination / target
        path.parent.mkdir(exist_ok=True)
        shutil.copyfile(RESULTS / path.name, path)


def chart():
    report = json.loads((RESULTS / "cli.json").read_text())
    rows = {(row["workload"], row["client"]): row for row in report["results"]
            if row["mode"] == "new"}
    if not report["cleanup_verified"] or any(r["failures"] or r["attempts"] != 30 for r in rows.values()):
        raise ValueError("Review benchmark outcomes and chart scope before publishing")
    options = "".join(f'<option value="{key}">{html.escape(title)}</option>' for key, title in TASKS.items())
    groups = []
    for task, title in TASKS.items():
        for stat, name in (("p50_ms", "Median"), ("p95_ms", "p95")):
            values = {key: rows[task, key][stat] for key in CLIENTS}
            scale = max(values.values())
            bars = "".join(
                f'<div class="timing-row"><span>{client}</span>'
                f'<span class="rail" aria-hidden="true"><span style="width:{100*values[key]/scale:.2f}%"></span></span>'
                f'<strong>{values[key]:.1f} ms</strong></div>'
                for key, client in CLIENTS.items()
            )
            hidden = "" if not groups else " hidden"
            groups.append(f'<div data-chart="{task}-{stat}"{hidden}>'
                          f'<span class="chart-label">{title} · {name}</span>{bars}</div>')
    return f'''<figure class="timings">
  <div class="timing-choice" hidden>
    <select aria-label="Command workload" id="workload">{options}</select>
    <select aria-label="Latency percentile" id="percentile">
      <option value="p50_ms">Median</option><option value="p95_ms">p95</option>
    </select>
  </div>
  <div aria-live="polite" aria-atomic="true">{"".join(groups)}</div>
  <figcaption>30 trials per tool and workload on one ARM64 Linux VM. Shorter is faster. SRT is Anthropic’s local Sandbox Runtime CLI. Hosted Claude was not timed.</figcaption>
</figure>'''
