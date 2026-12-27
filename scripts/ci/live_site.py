"""Smoke-test the deployed handbook without credentials or executing remote code."""

import json
from pathlib import Path
import time
from urllib.parse import urlsplit
from urllib.request import Request, urlopen
from xml.etree import ElementTree

ORIGIN = "https://boxmyagent.com"
ROOT = Path(__file__).resolve().parents[2]


def require(ok, reason):
    if not ok:
        raise RuntimeError(reason)


def fetch(url, **headers):
    # Identify our monitoring client consistently, even across different hostnames.
    request = Request(url, headers={"User-Agent": "BoxMyAgent-Site-Check/1.0", **headers})
    return urlopen(request, timeout=20)


def get(path, media, *, span=None):
    headers = {"Accept": media}
    if span:
        headers["Range"] = "bytes=" + span
    with fetch(ORIGIN + path, **headers) as response:
        require(response.url == ORIGIN + path, "unexpected redirect for " + path)
        require(response.status == (206 if span else 200), "wrong status for " + path)
        require(response.headers.get_content_type() == media, "wrong type for " + path)
        return response.read(5_000_000)


def main():
    manifest = json.loads(get("/docs.json", "application/json"))
    sitemap = ElementTree.fromstring(get("/sitemap.xml", "application/xml"))
    urls = {
        node.text for node in sitemap.findall(".//{*}loc")
    }
    require(len(urls) == len(manifest) and urls == {page["url"] for page in manifest},
            "canonical map and sitemap disagree")
    require(ORIGIN + "/sitemap.xml" in get("/robots.txt", "text/plain").decode(), "missing sitemap")
    guide = get("/llms.txt", "text/plain").decode()
    require("BoxMyAgent" in get("/AGENTS.md", "text/markdown").decode(), "missing agent guide")
    require("linkset" in json.loads(get("/.well-known/api-catalog", "application/linkset+json")),
            "missing API discovery")
    spec = json.loads(get("/openapi.json", "application/json"))
    require(spec == json.loads((ROOT / "docs/openapi.json").read_text()), "API contract drift")
    for page in manifest:
        path = urlsplit(page["url"]).path
        require(page["url"] == ORIGIN + path and path.startswith("/") and path.endswith("/"), path)
        require(page["markdown"] == page["url"] + "index.md" and page["markdown"] in guide, path)
        html = get(path, "text/html").decode()
        require(f'rel="canonical" href="{page["url"]}"' in html and "noindex" not in html, path)
        md = get(path, "text/markdown").decode()
        require(md.startswith("# " + page["title"] + "\n"), path)
        time.sleep(.15)
    with fetch("https://www.boxmyagent.com/docs/?source=check") as redirected:
        require(redirected.url == ORIGIN + "/docs/?source=check", "www redirect lost path or query")
    video = get("/demos/first-run.mp4", "video/mp4", span="0-127")
    require(len(video) == 128 and b"ftyp" in video, "video seeking failed")
    with fetch("https://get.boxmyagent.com/") as helper:
        require(helper.read(100_000) == (ROOT / "scripts/install.sh").read_bytes(),
                "installer hostname differs from the reviewed script")
    print(f"PASS {len(urls)} canonical pages and Markdown versions, sitemap, robots, agent guide, "
          "OpenAPI, video, redirect and installer")


if __name__ == "__main__":
    main()
