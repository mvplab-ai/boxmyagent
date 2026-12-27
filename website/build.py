"""Generate portable documentation. No network, runtime server or credentials."""

import argparse
import html
import json
import posixpath
import re
import shutil
from pathlib import Path
from urllib.parse import urlsplit
from xml.sax.saxutils import escape as xml

import discovery
import media
import latency
from contract import TOPICS, reference

ROOT = Path(__file__).resolve().parent
PROJECT = ROOT.parent
NAME = "BoxMyAgent"
NAV = {
    "Product": [("home", "Home", "box")],
    "Getting started": [
        ("intro", "Documentation", "book"),
        ("start-here", "Start here", "box"),
        ("quickstart", "Quickstart", "bolt"),
        ("install", "Installation", "download"),
        ("first-error", "My first error", "help"),
        ("practice", "Practice exercises", "terminal"),
        ("boxfork-vs-boxmyagent", "Boxfork vs BoxMyAgent", "layers"),
        ("compare", "Compare sandboxes", "layers"),
        ("sandbox-latency", "Command latency", "wave"),
        ("demos", "Feature demos", "wave"),
        ("diagrams", "Diagram library", "layers"),
        ("first-python", "First Python run", "code"),
        ("first-typescript", "First TypeScript run", "code"),
        ("compare-runs", "Compare two fixes", "fork"),
        ("for-agents", "For AI agents", "bot"),
    ],
    "How it works": [
        ("architecture", "Architecture", "layers"),
        ("glossary", "Concepts and IDs", "book"),
        ("lifecycle", "Sandbox lifecycle", "box"),
        ("command-execution", "Command execution", "terminal"),
        ("persistence", "Storage and recovery", "history"),
        ("runtime-contract", "Runtime contract", "cpu"),
        ("decisions", "Design decisions", "document"),
    ],
    "Working with sandboxes": [
        ("workspaces", "Workspaces", "box"),
        ("configuration", "Configuration and jobs", "document"),
        ("files-and-artifacts", "Files and artifacts", "layers"),
        ("ci", "CI integration", "terminal"),
        ("files-vs-live", "Forks and snapshots", "layers"),
        ("live-forks", "Live forks", "fork"),
        ("fork-recovery", "Fork recovery", "history"),
    ],
    "Clients and tools": [
        ("cli", "CLI", "terminal"),
        ("sdk", "Python SDK", "code"),
        ("typescript", "TypeScript SDK", "code"),
        ("http-walkthrough", "HTTP walkthrough", "plug"),
        ("event-streams", "Streams and cursors", "wave"),
        ("mcp", "MCP server", "plug"),
        ("managed-agents", "Managed agents", "bot"),
        ("model-boundary", "Model integration", "layers"),
    ],
    "Reinforcement learning": [
        ("rl", "Parallel rollouts", "wave"),
        ("rl-environment", "Build an environment", "code"),
        ("rl-replay", "Replay and evaluation", "history"),
    ],
    "Infrastructure": [
        ("host-checklist", "Host checklist", "book"),
        ("self-host", "Self-hosting", "server"),
        ("firecracker", "Firecracker", "cpu"),
        ("gpu", "GPU workloads", "cpu"),
        ("kubernetes", "Kubernetes", "layers"),
        ("benchmarks", "Benchmarks", "wave"),
    ],
    "Security and operations": [
        ("security", "Isolation and trust", "shield"),
        ("access-control", "Access control", "shield"),
        ("network-policy", "Network and secrets", "plug"),
        ("operations", "Operations", "server"),
        ("backup-restore", "Backup and restore", "history"),
        ("troubleshooting", "Troubleshooting", "help"),
        ("errors", "Error reference", "help"),
    ],
    "Contributing": [
        ("roadmap", "Roadmap and issues", "layers"),
        ("contributing", "Contributor guide", "book"),
        ("code-tour", "Source code tour", "layers"),
        ("change-guide", "A first change", "code"),
        ("testing", "Testing guide", "terminal"),
    ],
    "API reference": [("api", "API overview", "document")]
    + [("api-" + k, title, "code") for k, (title, _) in TOPICS.items()]
    + [("api-models", "Data models", "layers")],
}
LABELS = {
    slug: (section, title, icon)
    for section, items in NAV.items()
    for slug, title, icon in items
}
EXTRA = {"architecture.svg", "openapi.json", "llms.txt", "llms-full.txt", "docs.json"}
E = html.escape
ICON = {
    "book": "M3 5q4-2 9 1 5-3 9-1v14q-4-2-9 1-5-3-9-1zM12 6v14",
    "bolt": "M14 2 4 14h7l-1 8 10-12h-7z",
    "box": "m3 7 9-5 9 5v10l-9 5-9-5zM3 7l9 5 9-5m-9 5v10",
    "download": "M12 3v12m-5-5 5 5 5-5M4 15v5h16v-5",
    "bot": "M5 7h14a2 2 0 012 2v9a2 2 0 01-2 2H5a2 2 0 01-2-2V9a2 2 0 012-2M12 7V3H9m-1 9v3m8-3v3",
    "fork": "M7 3a2 2 0 1 0 .1 0M17 3a2 2 0 1 0 .1 0M12 17a2 2 0 1 0 .1 0M7 7v2a3 3 0 0 0 3 3h4a3 3 0 0 0 3-3V7M12 12v5",
    "layers": "m2 7 10-5 10 5-10 5zM2 12l10 5 10-5M2 17l10 5 10-5",
    "history": "M4 11a8.5 8.5 0 1 1 2 7M4 5v6h6m2-4v5l3 2",
    "terminal": "M4 4h16a1 1 0 0 1 1 1v14H3V5a1 1 0 0 1 1-1M7 9l3 3-3 3m6 0h4",
    "code": "m7 7-5 5 5 5m10-10 5 5-5 5m-4-13-3 16",
    "plug": "M5 8h14v3a7 7 0 0 1-14 0zM8 8V3m8 5V3m-4 15v4",
    "star": "M12 2.5l3 6.1 6.7 1-4.9 4.7 1.2 6.7-6-3.2L6 21l1.2-6.7-4.9-4.7 6.7-1Z",
    "wave": "M3 14h4l3-10 4 16 3-9h4",
    "server": "M3 4h18v6H3zM3 14h18v6H3zM7 7h1m-1 10h1",
    "cpu": "M5 5h14v14H5zM9 9h6v6H9zM9 2v3m6-3v3m-6 14v3m6-3v3M2 9h3m-3 6h3m14-6h3m-3 6h3",
    "shield": "M12 2Q7 5 4 5v6q0 7 8 11 8-4 8-11V5q-3 0-8-3M8 12l3 3 5-6",
    "help": "M12 3a9 9 0 1 0 .01 0M9 10a3 3 0 1 1 4.5 2.6q-1.5.6-1.5 2M12 17h.01",
    "document": "M5 3h9l5 5v13H5zM14 3v6h5M8 13h8m-8 4h6",
    "copy": "M9 8h11v13H9zM15 5V3H4v13h2",
    "search": "M10 3a7 7 0 1 0 .01 0m5 12 6 6",
    "theme": "M21 14A9 9 0 0 1 10 3a9 9 0 1 0 11 11Z",
    "menu": "M3 5h18M3 12h18M3 19h18",
    "down": "m6 9 6 6 6-6",
    "next": "m9 5 7 7-7 7",
    "previous": "m15 5-7 7 7 7",
}


def icon(key):
    return f'<svg aria-hidden="true" viewBox="0 0 24 24"><path d="{ICON[key]}"/></svg>'


def route(slug):
    if slug == "home":
        return ""
    if slug == "intro":
        return "docs/"
    if slug == "api" or slug.startswith("api-"):
        return "api/" if slug == "api" else "api/" + slug[4:] + "/"
    return "docs/" + slug + "/"


def slugify(s):
    return re.sub("[^a-z0-9]+", "-", s.lower()).strip("-")


def target(url, home, markdown=False):
    if url.startswith(("https://", "http://", "#")):
        return url
    name, _, anchor = url.partition("#")
    if name == "../../ROADMAP.md":
        name = "roadmap.md"
    if name.endswith(".md") and name[:-3] in LABELS:
        return (
            home
            + route(name[:-3])
            + ("index.md" if markdown else "index.html")
            + ("#" + anchor if anchor else "")
        )
    if name in latency.FILES:
        return home + latency.FILES[name]
    if name == "../../docs/openapi.json":
        return home + "openapi.json"
    if name.startswith("../../demos/") and name[6:] in media.ASSETS:
        return home + name[6:]
    if name in media.FIGURES:
        return home + name
    if name in EXTRA:
        return home + name
    raise ValueError(f"Unknown target {url}")


INLINE = re.compile(r"`([^`\n]+)`|\[([^\]\n]+)\]\(([^)\n]+)\)|\*\*([^*\n]+)\*\*")


def inline(text, home):
    parts, last = [], 0
    for m in INLINE.finditer(text):
        parts.append(E(text[last : m.start()]))
        code, label, url, bold = m.groups()
        if code:
            parts.append("<code>" + E(code) + "</code>")
        elif bold:
            parts.append("<strong>" + inline(bold, home) + "</strong>")
        else:
            parts.append(f'<a href="{E(target(url, home))}">{E(label)}</a>')
        last = m.end()
    return "".join(parts) + E(text[last:])


def highlight(src):
    pattern = r"""("[^\n"]*"|'[^\n']*'|#[^\n]*|\b(?:export|from|import|const|with|return|await|if|else|new|for|try|except|finally|def|True|False|true|false|null)\b|(?<!\S)(?:boxmyagent|boxmyagentd|python3|make|go|cd|node)\b|--[a-z][a-z0-9-]*)"""
    tokens = re.split(pattern, src)
    for i in range(1, len(tokens), 2):
        s = tokens[i]
        cls = (
            "comment"
            if s.startswith("#")
            else "str"
            if s[0] in "'\""
            else "flag"
            if s.startswith("--")
            else "kw"
        )
        tokens[i] = f'<span class="{cls}">{E(s)}</span>'
    tokens[::2] = map(E, tokens[::2])
    return "".join(tokens)


def codeblock(lang, src):
    label = {
        "sh": "Shell",
        "bash": "Bash",
        "python": "Python",
        "ts": "TypeScript",
        "json": "JSON",
        "toml": "TOML",
        "go": "Go",
    }.get(lang, lang or "Text")
    return f'<div class="sample"><div class="samplebar"><span>{E(label)}</span><button class="copy" title="Copy code" aria-label="Copy code">{icon("copy")}</button></div><pre><code>{highlight(src)}</code></pre></div>'


def parse_page(text, home):
    # Restricted, escaped Markdown for the reviewed docs in pages/.
    lines = text.strip().splitlines()
    if not lines[0].startswith("# ") or not lines[2]:
        raise ValueError(lines[:3])
    title, desc = lines[0][2:], re.sub(r"`|\*\*", "", lines[2])
    desc = re.sub(r"\[([^\]]+)\]\([^)]+\)", r"\1", desc)
    out, toc, index = [], [], []
    current = ("", title)
    body = []
    i = 1
    while i < len(lines):
        line = lines[i]
        i += 1
        if not line.strip():
            continue
        if line.startswith("```"):
            lang = line[3:].strip()
            snippet = []
            while i < len(lines) and lines[i].strip() != "```":
                snippet.append(lines[i])
                i += 1
            if i >= len(lines):
                raise ValueError("Missing code fence in " + title)
            i += 1
            src = "\n".join(snippet)
            out.append(codeblock(lang, src))
            body.append(src)
        elif line.startswith("!["):
            diagram = re.fullmatch(r"!\[([^\]]+)\]\(([^)]+)\)", line)
            if not diagram or diagram[2] not in media.FIGURES | {"architecture.svg"}:
                raise ValueError("Expected a reviewed local diagram")
            alt, image = diagram.groups()
            caption = "Open the diagram at full size."
            if i < len(lines) and lines[i].strip():
                caption = lines[i]
                i += 1
                body.append(caption)
            body.append(alt)
            out.append(
                f'<figure class="diagram"><a href="{home}{image}">'
                f'<img loading="lazy" src="{home}{image}" alt="{E(alt)}"></a>'
                f'<figcaption>{E(caption)}</figcaption></figure>'
            )
        elif line.startswith(("## ", "### ")):
            index.append((*current, " ".join(body)))
            body = []
            _, heading = line.split(" ", 1)
            base = slugify(heading)
            anchor = base
            count = 1
            while any(a == anchor for a, _ in toc):
                count += 1
                anchor = base + "-" + str(count)
            current = (anchor, heading)
            toc.append(current)
            level = 2 if line.startswith("## ") else 3
            label = inline(heading, home)
            if re.match(r"^(GET|PUT|DELETE|POST|PATCH) /", heading):
                verb, path = heading.split(" ", 1)
                label = (
                    f'<span class="method {verb}">{verb}</span> <code>{E(path)}</code>'
                )
            out.append(
                f'<h{level} id="{anchor}">{label}<a href="#{anchor}" aria-label="Section link">#</a></h{level}>'
            )
        elif line.startswith("|"):
            block = [line]
            while i < len(lines) and lines[i].startswith("|"):
                block.append(lines[i])
                i += 1
            rows = []
            for ri, row in enumerate(block):
                if ri == 1:
                    if not re.fullmatch(r"[| :\-]+", row):
                        raise ValueError(row)
                    continue
                tag = "th" if ri == 0 else "td"
                cells = [
                    c.strip().replace(r"\|", "|")
                    for c in re.split(r"(?<!\\)\|", row.strip()[1:-1])
                ]
                body.extend(cells)
                rows.append(
                    "<tr>"
                    + "".join(f"<{tag}>{inline(v, home)}</{tag}>" for v in cells)
                    + "</tr>"
                )
            out.append(
                '<div class="tablewrap"><table><thead>'
                + rows[0]
                + "</thead><tbody>"
                + "".join(rows[1:])
                + "</tbody></table></div>"
            )
        elif re.match(r"^(?:-|\d+\.) ", line):
            tag = "ul" if line.startswith("-") else "ol"
            rows = [line]
            while i < len(lines) and re.match(r"^(?:-|\d+\.) ", lines[i]):
                rows.append(lines[i])
                i += 1
            body.extend(rows)
            out.append(
                f"<{tag}>"
                + "".join(
                    "<li>" + inline(r.split(" ", 1)[1], home) + "</li>" for r in rows
                )
                + f"</{tag}>"
            )
        else:
            body.append(line)
            out.append("<p>" + inline(line, home) + "</p>")
    index.append((*current, " ".join(body)))
    return title, desc, "\n".join(out), toc, index


def logo():
    return """<svg class="logo" viewBox="0 0 32 32" aria-hidden="true" stroke="none" fill="none" stroke-linecap="round" stroke-linejoin="round">
    <path fill="currentColor" stroke="none" d="M16 0 31 8 16 16 1 8ZM1 10l14 7.5V32L1 24.5Zm30 0L17 17.5V32l14-7.5Z"/>
    <path stroke="white" stroke-width="1.75" d="m5 16 3 4-3 1m4.6 2 2.4 1.3"/>
    </svg>"""


def sidebar(slug, home):
    parts = []
    for section, items in NAV.items():
        if section == "Product":
            continue
        show = any(key == slug for key, _, _ in items)
        if slug == "intro" and section == "How it works":
            show = True
        parts.append(
            f'<details class="chapter"{" open" if show else ""}>'
            f'<summary>{E(section)}{icon("down")}</summary>'
        )
        for key, label, glyph in items:
            active = ' aria-current="page"' if key == slug else ""
            parts.append(
                f'<a{active} href="{home + route(key)}index.html">{icon(glyph)}{E(label)}</a>'
            )
        parts.append("</details>")
    return "".join(parts)


def pager(slug, home):
    links = []
    keys = list(LABELS)
    for direction, offset in [("Previous", -1), ("Next", 1)]:
        idx = keys.index(slug) + offset
        if 0 <= idx < len(keys):
            key = keys[idx]
            links.append(
                f'<a class="{direction}" href="{home + route(key)}index.html"><small>{direction}</small>{E(LABELS[key][1])}</a>'
            )
    return (
        '<nav class="pager" aria-label="More documentation">'
        + "".join(links)
        + "</nav>"
    )


def markdown(text, root):
    parts = text.split("```")
    for i in range(0, len(parts), 2):
        parts[i] = re.sub(
            r"\]\(([^)\n]+)\)",
            lambda m: "](" + target(m[1], root, True) + ")",
            parts[i],
        )
    return "```".join(parts)


def document(slug, page, home, origin, raw):
    title, summary, article, toc, _ = page
    category, label, _ = LABELS[slug]
    landing = slug == "home"
    api = slug.startswith("api")
    breadcrumb = E(category) + " " + icon("next") + " " + E(label)
    nav = "".join(
        f'<a class="{"active" if active else ""}" href="{home + route(k)}index.html">{name}</a>'
        for k, name, active in [
            ("intro", "Documentation", not landing and not api and slug not in ("demos", "for-agents", "roadmap")),
            ("demos", "Demos", slug == "demos"),
            ("api", "API reference", api),
            ("for-agents", "For agents", slug == "for-agents"),
            ("roadmap", "Roadmap", slug == "roadmap"),
        ]
    )
    top = f'<a class="identity" href="{home}index.html">{logo()}<span>{NAME}</span></a>'
    sections = "".join(f'<a href="#{a}">{E(t.strip("`"))}</a>' for a, t in toc)
    meta = '<meta name="robots" content="noindex,nofollow,noarchive">'
    summary = discovery.description(summary)
    seo_title = discovery.page_title(slug, title) + " | " + NAME
    alternate = "index.md"
    if origin:
        alternate = origin + "/" + route(slug) + "index.md"
        meta = discovery.public_tags(origin, route(slug), seo_title, summary, category)
    search = f'<button class="search" aria-label="Search docs">{icon("search")}<span>Search docs</span><kbd>⌘ K</kbd></button>'
    copy = f'''<div class="tools"><button class="pagecopy">{icon("copy")}Copy page</button>
        <details class="options"><summary aria-label="More page formats">{icon("down")}</summary>
        <div><a href="index.md">View Markdown</a><a href="{home}llms.txt">Agent index</a><a href="{home}openapi.json">OpenAPI JSON</a></div></details></div>'''
    extras = ""
    repository = ""
    if landing:
        repository = f'<a class="repo-link" href="{discovery.REPO}" aria-label="BoxMyAgent on GitHub">{icon("star")}GitHub</a>'
        content = re.sub(
            r"@([a-z]+)@", lambda match: icon(match[1]), (ROOT / "home.html").read_text()
        )
        content = content.replace("@timing-chart@", latency.chart())
        content = content.replace("@first-run@", media.player(media.VIDEOS["first-run"], home))
        extras = '<link rel="stylesheet" href="home.css"><script defer src="home.js"></script>'
    else:
        if slug == "demos":
            article = article.split("<h2", 1)[0] + media.library(
                home, lambda guide: target(guide + ".md", home)
            )
        else:
            clips = [d for d in media.VIDEOS.values() if d["guide"] == slug]
            if clips:
                players = "".join(media.card(d, home) for d in clips)
                article = article.replace("</p>", "</p>" + players, 1)
        content = f'''<div class="frame">
<nav id="sidebar" aria-label="Documentation">{sidebar(slug, home)}</nav><button class="veil" tabindex="-1" aria-label="Close sidebar"></button>
<main id="main"><div class="crumbs"><span>{breadcrumb}</span>{copy}</div>
<h1>{E(title)}</h1>
<article>{article}</article>
{pager(slug, home)}</main>
<aside><nav aria-label="On this page"><strong>On this page</strong>{sections}</nav>
<div class="formats"><a href="index.md">{icon("document")}View Markdown</a><a href="{home}llms.txt">{icon("bot")}Agent index</a></div></aside>
</div>
'''
    return f'''<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>{E(seo_title)}</title><meta name="description" content="{E(summary[:170])}">
{meta}<meta property="og:title" content="{E(seo_title)}"><meta property="og:description" content="{E(summary[:170])}">
<link rel="alternate" type="text/markdown" href="{alternate}"><link rel="icon" href="{home}mark.svg" type="image/svg+xml">
<link rel="stylesheet" href="{home}docs.css"><script defer src="{home}search.js"></script><script defer src="{home}docs.js"></script><script defer src="{home}terminal.js"></script>
{extras}</head>
<body class="{'landing' if landing else 'reader'}" data-home="{home}">
<noscript><style>.menu,.theme,.search,.copy,.tools{{display:none}}</style>
<a class="plain-index" href="{home}llms.txt">All documentation in Markdown</a></noscript>
<a class="skip" href="#main">Skip to content</a>
<header><div class="bar"><button class="menu" aria-label="Toggle navigation" aria-controls="{'navigation' if landing else 'sidebar'}" aria-expanded="false">{icon("menu")}</button>
{top}<nav id="navigation" class="toplinks" aria-label="Sections">{nav}</nav>
{search}<button class="theme" aria-label="Change theme" title="Change theme">{icon("theme")}</button>{repository}</div></header>
{content}
<dialog aria-label="Search documentation"><div class="query">{icon("search")}<input type="search" autocomplete="off" placeholder="Search documentation…" aria-label="Search documentation"><button aria-label="Close search">Esc</button></div><div class="hits"></div><footer>↑ ↓ Navigate &nbsp; ↵ Open &nbsp; Esc Close</footer></dialog>
<div class="notice" role="status"></div><script type="application/json" id="markdown">{json.dumps(raw).replace("<", chr(92) + "u003c")}</script>
</body></html>'''


def generate(destination, origin=""):
    if origin:
        u = urlsplit(origin)
        if (
            u.scheme != "https"
            or not u.hostname
            or u.path
            or u.query
            or u.fragment
            or not re.fullmatch(r"https://[a-z0-9.-]+", origin)
        ):
            raise ValueError("Expected an HTTPS origin without a path")
    contract = PROJECT / "docs/openapi.json"
    spec = json.loads(contract.read_text())
    sources = {p.stem: p.read_text() for p in (ROOT / "pages").glob("*.md")}
    # Keep the repository and the handbook on one list of contributor tasks.
    sources["roadmap"] = (PROJECT / "ROADMAP.md").read_text().replace("](website/pages/", "](")
    sources.update(reference(spec))
    if sources.keys() != LABELS.keys():
        raise ValueError("Update navigation for " + str(sources.keys() ^ LABELS.keys()))
    destination.mkdir(parents=True, exist_ok=True)
    media.export(destination, route)
    latency.export(destination)
    for asset in ["docs.js", "docs.css", "terminal.js", "home.css", "home.js", "checkout.svg"]:
        shutil.copyfile(ROOT / asset, destination / asset)
    shutil.copyfile(ROOT / "pages/architecture.svg", destination / "architecture.svg")
    shutil.copyfile(contract, destination / "openapi.json")
    mark = logo().split("<svg ", 1)[1].split("</svg>")[0]
    (destination / "mark.svg").write_text(
        '<svg xmlns="http://www.w3.org/2000/svg" '
        + mark.replace("currentColor", "#2359d5")
        + "</svg>"
    )
    manifest = []
    search = []
    prefix = origin + "/" if origin else ""
    index = [
        "# " + NAME,
        "",
        "> Self-hosted Linux sandboxes for coding agents and reinforcement learning. The CLI and SDK name is boxmyagent.",
        "",
        "Use an authorized controller. Check capabilities before selecting a runtime. Treat uncertain command outcomes as requiring verification.",
        "",
    ]
    if origin:
        index.extend([
            "## Start here", "",
            f"- [Agent guide]({prefix}AGENTS.md)",
            f"- [Self-hosted source and releases]({discovery.REPO})",
            f"- [API catalog]({prefix}.well-known/api-catalog)",
            "",
            "This site documents the software. Send credentials and workloads only to your own controller.",
            "",
        ])
    full = ["# " + NAME, ""]
    last = None
    for slug, (section, label, _) in LABELS.items():
        path = route(slug)
        home = "../" * path.count("/")
        folder = destination / path
        folder.mkdir(parents=True, exist_ok=True)
        source = sources[slug]
        page = parse_page(source, home)
        title, description, _, _, sections = page
        raw = markdown(source, prefix if origin else home)
        absolute = markdown(source, prefix)
        body = document(slug, page, home, origin, raw)
        if origin:

            def clean_link(match, path=path):
                path_to_page = posixpath.normpath("/" + path + match[1])
                return 'href="' + path_to_page.rstrip("/") + '/' + (match[2] or "") + '"'

            body = re.sub(
                r'href="((?:[.][.]/)*(?:[a-z0-9-]+/)*)index\.html(#[a-z0-9-]+)?"', clean_link, body
            )
        (folder / "index.html").write_text(body)
        (folder / "index.md").write_text(raw)
        if section != last:
            index.extend(([""] if last else []) + ["## " + section, ""])
            last = section
        mdurl = prefix + path + "index.md"
        index.append(f"- [{title}]({mdurl}): {description}")
        full.extend([absolute.strip(), ""])
        manifest.append(
            {
                "title": title,
                "section": section,
                "url": prefix + path + ("" if origin else "index.html"),
                "markdown": mdurl,
                "summary": description,
            }
        )
        for anchor, name, words in sections:
            if slug == "home" and anchor:
                # The landing page has interactive sections in place of Markdown headings.
                anchor = {
                    "where-does-my-code-run": "overview",
                    "install-the-cli": "install",
                    "try-the-prebuilt-demo": "watch",
                    "compare-two-runs": "comparison",
                    "why-use-boxmyagent": "latency",
                    "choose-a-workflow": "explore",
                }.get(anchor, "")
            search.append(
                [
                    label,
                    section,
                    name,
                    path
                    + ("" if origin else "index.html")
                    + ("#" + anchor if anchor else ""),
                    words,
                ]
            )
    index.extend(
        [
            "",
            "## Reference",
            "",
            f"- [OpenAPI]({prefix}openapi.json)",
            f"- [Full text]({prefix}llms-full.txt)",
            f"- [Page index]({prefix}docs.json)",
        ]
    )
    (destination / "docs.json").write_text(
        json.dumps(manifest, ensure_ascii=False, indent=2)
    )
    (destination / "llms.txt").write_text("\n".join(index) + "\n")
    (destination / "llms-full.txt").write_text("\n".join(full))
    (destination / "search.js").write_text(
        "window.docsIndex=" + json.dumps(search, ensure_ascii=False) + ";\n"
    )
    sitemap = destination / "sitemap.xml"
    if origin:
        discovery.write_files(destination, origin)
        shutil.copyfile(ROOT / "share.png", destination / "share.png")
        urls = "".join(f"<url><loc>{xml(row['url'])}</loc></url>\n" for row in manifest)
        sitemap.write_text(
            '<?xml version="1.0" encoding="UTF-8"?>\n<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">\n'
            + urls
            + "</urlset>\n"
        )
        robots = "User-agent: *\nAllow: /\nSitemap: " + origin + "/sitemap.xml\n"
    else:
        sitemap.unlink(missing_ok=True)
        robots = "User-agent: *\nDisallow: /\n"
    (destination / "robots.txt").write_text(robots)
    print(
        f"Built {len(manifest)} pages and {len(search)} indexed sections in {destination}"
    )


if __name__ == "__main__":
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument(
        "--origin",
        default="",
        help="Optional HTTPS origin for a local production build. No upload.",
    )
    ap.add_argument("--proofs", type=Path, help="Directory of public Google and IndexNow challenges")
    args = ap.parse_args()
    if args.proofs and args.origin != "https://boxmyagent.com":
        ap.error("Verification challenges belong only on the canonical host")
    output = PROJECT / "bin" / ("web-export" if args.origin else "docs")
    generate(output, args.origin)
    if args.proofs:
        discovery.verify_ownership(args.proofs, output)
