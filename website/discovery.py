"""Search and documentation discovery for the public, read-only documentation host."""

import html
import json
import re
import textwrap

REPO = "https://github.com/mvplab-ai/boxmyagent"
NAME = "BoxMyAgent"


def page_title(slug, title):
    if slug == "home":
        return "Self-hosted AI agent sandboxes for Linux"
    if slug == "intro":
        return "AI agent sandbox documentation and quickstart"
    if slug.startswith("api-") and "API" not in title:
        return title + " API"
    return title


def description(summary):
    if len(summary) <= 165:
        return summary
    first, _, _ = summary.partition(". ")
    if 100 <= len(first) < 165:
        return first + "."
    return textwrap.shorten(summary, width=165, placeholder="…")


def public_tags(origin, path, title, summary, category):
    url = origin + "/" + path
    image = origin + "/share.png"
    publisher = {
        "@type": "Organization",
        "name": "MVPLAB AI",
        "url": "https://github.com/mvplab-ai",
    }
    ld = {
        "@context": "https://schema.org",
        "@type": "TechArticle" if path else "WebSite",
        "headline": title,
        "description": summary,
        "url": url,
        "image": image,
        "inLanguage": "en",
        "publisher": publisher,
    }
    if path:
        ld.update({
            "mainEntityOfPage": url,
            "articleSection": category,
            "author": publisher,
            "isPartOf": {"@type": "WebSite", "name": NAME, "url": origin + "/"},
        })
    else:
        ld["name"] = NAME
        ld["mainEntity"] = {
            "@type": "SoftwareSourceCode",
            "name": NAME,
            "codeRepository": REPO,
            "license": "https://www.apache.org/licenses/LICENSE-2.0",
            "programmingLanguage": ["Go", "Python", "TypeScript"],
            "description": summary,
            "url": origin + "/",
            "author": publisher,
        }
    tags = [
        f'<link rel="canonical" href="{url}">',
        f'<link rel="api-catalog" href="{origin}/.well-known/api-catalog">',
        f'<link rel="sitemap" type="application/xml" href="{origin}/sitemap.xml">',
        f'<link rel="author" href="{REPO}">',
        f'<meta property="og:url" content="{url}">',
        f'<meta property="og:site_name" content="{NAME}">',
        f'<meta property="og:type" content="{"article" if path else "website"}">',
        f'<meta property="og:image" content="{image}">',
        '<meta property="og:image:width" content="1200">',
        '<meta property="og:image:height" content="630">',
        '<meta property="og:image:alt" content="BoxMyAgent runs independent copies of a checkout in Linux sandboxes.">',
        '<meta name="twitter:card" content="summary_large_image">',
        f'<meta name="twitter:image" content="{image}">',
        f'<meta name="twitter:title" content="{html.escape(title)}">',
        f'<meta name="twitter:description" content="{html.escape(summary)}">',
        '<meta name="robots" content="index,follow,max-image-preview:large,max-snippet:-1,max-video-preview:-1">',
        '<script type="application/ld+json">' + json.dumps(ld).replace("<", r"\u003c") + '</script>',
    ]
    return "\n".join(tags)


def write_files(destination, origin):
    # Use the same reviewed guide for the short path and the handbook.
    (destination / "AGENTS.md").write_bytes((destination / "docs/for-agents/index.md").read_bytes())
    catalog = {"linkset": [{
        "anchor": origin + "/api/",
        "service-desc": [{"href": origin + "/openapi.json", "type": "application/vnd.oai.openapi+json"}],
        "service-doc": [{"href": origin + "/api/", "type": "text/html"},
                        {"href": origin + "/api/index.md", "type": "text/markdown"}],
    }]}
    directory = destination / ".well-known"
    directory.mkdir(exist_ok=True)
    (directory / "api-catalog").write_text(json.dumps(catalog, indent=2) + "\n")

def verify_ownership(directory, destination):
    """Only public, literal verification challenges belong in the production export."""
    records = {}
    for file in directory.iterdir():
        if file.is_symlink() or not file.is_file() or file.stat().st_size > 256:
            raise ValueError("Expected a small, regular verification file")
        if re.fullmatch(r"google[a-f0-9]{16}\.html", file.name):
            expected = "google-site-verification: " + file.name
        elif re.fullmatch(r"[a-f0-9]{32}\.txt", file.name):
            expected = file.stem
        else:
            raise ValueError(f"Unexpected verification file {file.name}")
        if file.read_text().strip() != expected:
            raise ValueError(f"Invalid verification data for {file.name}")
        records[file.name] = file.read_bytes()
    if not all(any(name.endswith(ext) for name in records) for ext in (".txt", ".html")):
        raise ValueError("Both Google and IndexNow proofs are required for this site")
    for name, data in records.items():
        (destination / name).write_bytes(data)
