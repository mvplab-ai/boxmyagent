"""Check the static site as a reader, a crawler and an offline client."""

import json
import math
import re
import tempfile
import unittest
from html.parser import HTMLParser
from pathlib import Path
from urllib.parse import urljoin, urlsplit
from xml.etree import ElementTree

import build


class Reader(HTMLParser):
    def __init__(self, text):
        super().__init__()
        self.ids = []
        self.links = []
        self.canonical = []
        self.headings = 0
        self.meta = {}
        self.feed(text)
        self.close()

    def handle_starttag(self, tag, attrs):
        values = dict(attrs)
        if "id" in values:
            self.ids.append(values["id"])
        if tag == "h1":
            self.headings += 1
        if tag == "meta":
            self.meta[values.get("name")] = values.get("content")
        if values.get("rel") == "canonical":
            self.canonical.append(values["href"])
        for key in ("href", "src", "poster"):
            if key in values:
                self.links.append(values[key])


class Site(unittest.TestCase):
    def assert_terminal_recording(self, path):
        """Check a complete UTF-8 Asciicast v2 stream, including event ordering."""
        lines = path.read_bytes().decode("utf-8").removesuffix("\n").split("\n")
        self.assertGreater(len(lines), 1, path)
        header = json.loads(lines[0], parse_constant=self.fail)
        self.assertIsInstance(header, dict)
        self.assertEqual(header["version"], 2)
        for key in ("width", "height"):
            self.assertIs(type(header[key]), int)
            self.assertGreater(header[key], 0)
        last = 0
        has_output = False
        for number, line in enumerate(lines[1:], 2):
            event = json.loads(line, parse_constant=self.fail)
            self.assertIsInstance(event, list)
            self.assertEqual(len(event), 3, (path, number))
            timestamp, kind, data = event
            self.assertIn(type(timestamp), (float, int))
            self.assertTrue(math.isfinite(timestamp))
            self.assertGreaterEqual(timestamp, last, (path, number))
            self.assertIn(kind, ("o", "i", "m", "r"))
            self.assertIsInstance(data, str)
            last = timestamp
            if kind == "o" and data.strip():
                has_output = True
        self.assertTrue(has_output, path)

    def check_build(self, origin):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            build.generate(root, origin)
            pages = json.loads((root / "docs.json").read_text())
            self.assertEqual(len(pages), len(build.LABELS))
            self.assertGreaterEqual(len(pages), 28)
            index = (root / "llms.txt").read_text()
            full = (root / "llms-full.txt").read_text()
            spec = json.loads((root / "openapi.json").read_text())
            self.assertEqual(
                spec, json.loads((build.PROJECT / "docs/openapi.json").read_text())
            )
            for path, operations in spec["paths"].items():
                for verb in operations:
                    self.assertIn(f"## {verb.upper()} /v1{path}\n", full)
            html = {}
            urls = {p["url"] for p in pages}
            self.assertEqual(len(urls), len(pages))
            if origin:
                sitemap = ElementTree.parse(root / "sitemap.xml")
                self.assertEqual({n.text for n in sitemap.findall(".//{*}loc")}, urls)
                self.assertIn("Allow: /", (root / "robots.txt").read_text())
            else:
                self.assertFalse((root / "sitemap.xml").exists())
                self.assertIn("Disallow: /", (root / "robots.txt").read_text())
            for page in pages:
                file = root / urlsplit(page["url"]).path.lstrip("/")
                if file.is_dir():
                    file = file / "index.html"
                raw = file.with_name("index.md").read_text()
                self.assertIn("(" + page["markdown"] + ")", index)
                self.assertTrue(raw.startswith("# " + page["title"] + "\n"))
                self.assertIn("# " + page["title"] + "\n", full)
                self.assertEqual(raw.count("```") % 2, 0)
                text = file.read_text()
                doc = html[file] = Reader(text)
                self.assertEqual(doc.headings, 1)
                self.assertTrue(doc.meta["description"])
                self.assertEqual(len(doc.ids), len(set(doc.ids)), file)
                if origin:
                    self.assertEqual(doc.canonical, [page["url"]])
                    self.assertNotIn("noindex", text)
                    self.assertEqual(
                        json.loads(
                            re.search(r'application/ld\+json">(.*?)</script>', text)[1]
                        )["url"],
                        page["url"],
                    )
                else:
                    self.assertEqual(doc.canonical, [])
                    self.assertIn("noindex", doc.meta["robots"])
                self.assertEqual(
                    json.loads(re.search(r'id="markdown">(.*?)</script>', text)[1]), raw
                )
            for file, doc in html.items():
                for ref in doc.links:
                    base = (
                        "https://preview.invalid/" + file.relative_to(root).as_posix()
                    )
                    to = urlsplit(urljoin(base, ref))
                    if to.hostname != "preview.invalid":
                        self.assertEqual(to.scheme, "https")
                        continue
                    target = root / to.path.lstrip("/")
                    if target.is_dir():
                        target = target / "index.html"
                    self.assertTrue(target.is_file(), (file, ref))
                    if to.fragment:
                        self.assertIn(to.fragment, html[target].ids, (file, ref))

    def test_handbook_routes_and_diagram(self):
        # These are entry points from the repository, client tutorials and wiki.
        for slug in ("quickstart", "architecture", "contributing", "testing",
                     "code-tour", "first-python", "first-typescript", "compare-runs"):
            self.assertIn(slug, build.LABELS)
            self.assertEqual(build.route(slug), f"docs/{slug}/")
        self.assertEqual(len(build.LABELS), sum(map(len, build.NAV.values())))
        with tempfile.TemporaryDirectory() as output:
            root = Path(output)
            build.generate(root)
            pages = root / "docs/architecture"
            self.assertIn('src="../../architecture.svg"', (pages / "index.html").read_text())
            self.assertIn('](../../architecture.svg)', (pages / "index.md").read_text())
            self.assertIn('](architecture.svg)', (root / "llms-full.txt").read_text())
            self.assertEqual((root / "architecture.svg").read_bytes(),
                             (build.ROOT / "pages/architecture.svg").read_bytes())
        with self.assertRaises(ValueError):
            build.parse_page("# Test\n\nExample.\n\n![Example](../private.svg)", "")

    def test_learning_path(self):
        for slug in ("start-here", "practice", "first-error", "diagrams", "demos"):
            self.assertIn(slug, build.LABELS)
        with tempfile.TemporaryDirectory() as output:
            root = Path(output)
            build.generate(root)
            videos = json.loads((root / "demos/catalog.json").read_text())
            transcript = (root / "demos/README.md").read_text()
            for url in re.findall(r"\]\(([^)]+)\)", "\n".join(transcript.split("```")[::2])):
                if not url.startswith("#"):
                    file = (root / "demos" / url).resolve()
                    self.assertTrue(file.is_relative_to(root.resolve()) and file.is_file(), url)
            self.assertGreaterEqual(len(videos), 34)
            self.assertEqual(len(videos), len({v["id"] for v in videos}))
            gallery = (root / "docs/demos/index.html").read_text()
            raw = (root / "docs/demos/index.md").read_text()
            self.assertNotIn("autoplay", gallery)
            for video in videos:
                name = video["id"]
                self.assertRegex(name, "^[a-z0-9-]+$")
                self.assertGreaterEqual(len(video["steps"]), 3)
                self.assertTrue((build.PROJECT / video["evidence"]).is_file())
                self.assertIn(f'id="demo-{name}"', gallery)
                self.assertIn(f'id="transcript-{name}"', gallery)
                self.assertIn(f'demos/{name}.mp4', raw)
                page = (root / build.route(video["guide"]) / "index.html").read_text()
                for ext in ("mp4", "vtt", "jpg", "cast"):
                    media = f"demos/{name}.{ext}"
                    self.assertIn(media, gallery)
                    self.assertIn(media, page)
                    self.assertEqual((root / media).read_bytes(), (build.PROJECT / media).read_bytes())
                self.assert_terminal_recording(root / f"demos/{name}.cast")
                for html in (gallery, page):
                    self.assertIn(f'href="../../demos/{name}.cast" download>Terminal recording</a>', html)
                self.assertIn(f'demos/{name}.mp4', (build.PROJECT / "README.md").read_text())
                vtt = (root / f"demos/{name}.vtt").read_text()
                self.assertEqual(vtt.count(" --> "), len(video["steps"]))
                for step in video["steps"]:
                    self.assertIn("00:" + step["at"] + ".000 --> ", vtt)
                    for field in ("title", "command", "output", "note"):
                        self.assertIn(step[field], transcript)
            diagrams = (root / "docs/diagrams/index.html").read_text()
            figures = list((root / "figures").glob("*.svg"))
            self.assertGreaterEqual(len(figures), 18)
            for figure in figures:
                self.assertIn(f'figures/{figure.name}', diagrams)
                xml = ElementTree.parse(figure)
                self.assertTrue(xml.findtext("{*}title"))
                self.assertTrue(xml.findtext("{*}desc"))

    def test_media_paths(self):
        for url in ("figures/../private.svg", "../../demos/../file.mp4", "../../demos/secret.mp4",
                    "../../demos/secret.cast", "../../demos/../private.cast"):
            with self.assertRaises(ValueError):
                build.target(url, "")

    def test_product_homepage_and_documentation_are_distinct(self):
        for origin in ("", "https://boxmyagent.com"):
            with self.subTest(origin=origin), tempfile.TemporaryDirectory() as output:
                root = Path(output)
                build.generate(root, origin)
                landing = (root / "index.html").read_text()
                header = landing.split("<header>", 1)[1].split("</header>", 1)[0]
                # The navigation menu is collapsed on phones. Keep the repo link outside it.
                self.assertIn(build.discovery.REPO, Reader(header.split("</nav>", 1)[1]).links)
                self.assertIn('id="comparison"', landing)
                self.assertIn("BoxMyAgent", landing)
                self.assertIn("reports/tests.xml", landing)
                choice = "docs/boxfork-vs-boxmyagent/"
                link = "/" + choice if origin else choice + "index.html"
                self.assertIn(f'href="{link}"', landing.split('id="comparison"')[0])
                guide = (root / choice / "index.md").read_text()
                self.assertIn("https://boxfork.dev/", guide)
                self.assertIn("docs/compare-runs/index.md", guide)
                self.assertIn(choice + "index.md", (root / "llms.txt").read_text())
                if origin:
                    self.assertIn(choice + "index.md", (root / "AGENTS.md").read_text())
                self.assertIn('href="demos/first-run.cast" download>Terminal recording</a>', landing)
                self.assertIn('href="/docs/"' if origin else 'href="docs/index.html"', landing)
                self.assertIn('id="sidebar"', (root / "docs/index.html").read_text())
                self.assertTrue((root / "home.js").is_file())
                self.assertTrue((root / "home.css").is_file())

    def test_homepage_install_commands_work_without_javascript(self):
        version = json.loads((build.PROJECT / "sdk/typescript/package.json").read_text())["version"]
        metadata = (build.PROJECT / "sdk/python/pyproject.toml").read_text()
        python_version = re.search(r'^version = "([^"]+)"', metadata, re.M)[1]
        options = {
            "cli": ("curl -fsSL https://get.boxmyagent.com | sh", "install", "one-line-install"),
            "python": (f"python3 -m pip install boxmyagent=={python_version}", "install", "python-from-pypi"),
            "node": (f"npm install https://github.com/mvplab-ai/boxmyagent/releases/download/v{version}/boxmyagent-{version}.tgz", "install", "typescript-from-npm"),
            "guest": (f"docker pull ghcr.io/mvplab-ai/boxmyagent-python:{version}", "self-host", "use-the-github-packages-image"),
        }
        for origin in ("", "https://boxmyagent.com"):
            with self.subTest(origin=origin), tempfile.TemporaryDirectory() as output:
                root = Path(output)
                build.generate(root, origin)
                page = (root / "index.html").read_text()
                install = page.split('id="install"', 1)[1].split("</section>", 1)[0]
                self.assertIn('role="tablist"', install)
                for name, (command, guide, anchor) in options.items():
                    self.assertIn(f'aria-controls="install-{name}"', install)
                    panel = install.split(f'id="install-{name}"', 1)[1].split("</div>", 1)[0]
                    self.assertNotIn("hidden", panel.split(">", 1)[0])
                    self.assertIn(f"<code>{command}</code>", panel)
                    self.assertIn('class="copy"', panel)
                    path = f"/docs/{guide}/" if origin else f"docs/{guide}/index.html"
                    self.assertIn(f'href="{path}#{anchor}"', panel)

    def test_roadmap_uses_repository_tasks_in_both_exports(self):
        source = (build.PROJECT / "ROADMAP.md").read_text()
        issues = set(re.findall(r"https://github.com/mvplab-ai/boxmyagent/issues/\d+", source))
        self.assertTrue(issues, "Link the current tasks from ROADMAP.md")
        for origin in ("", "https://boxmyagent.com"):
            with self.subTest(origin=origin), tempfile.TemporaryDirectory() as output:
                root = Path(output)
                build.generate(root, origin)
                guide = root / "docs/roadmap"
                page = (guide / "index.html").read_text()
                markdown = (guide / "index.md").read_text()
                for url in issues:
                    self.assertIn(f'href="{url}"', page)
                    self.assertIn(url, markdown)
                self.assertNotIn("](website/pages/", markdown)
                self.assertIn("docs/contributing/index.md", markdown)
                self.assertIn("docs/roadmap/index.md", (root / "llms.txt").read_text())
                self.assertIn("docs/roadmap/index.md", (root / "docs/contributing/index.md").read_text())
                self.assertIn("docs/roadmap/", (root / "index.html").read_text())
                if origin:
                    self.assertIn("docs/roadmap/", (root / "sitemap.xml").read_text())
                    self.assertIn("docs/roadmap/index.md", (root / "AGENTS.md").read_text())

    def test_benchmark_evidence_is_shipped_and_matches_pages(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            build.generate(root, "https://boxmyagent.com")
            landing = (root / "index.html").read_text()
            self.assertIn('href="/docs/compare/"', landing)
            self.assertIn('href="/docs/sandbox-latency/"', landing)
            page = (root / "docs/sandbox-latency/index.md").read_text()
            for filename in ("cli.json", "sdk.json"):
                public = root / "benchmarks" / filename
                source = build.PROJECT / "proof/latency/results" / filename
                self.assertEqual(public.read_bytes(), source.read_bytes())
                report = json.loads(public.read_text())
                self.assertTrue(report["cleanup_verified"])
                for row in report["results"]:
                    if row["workload"] in ("run_wait", "exec_wait"):
                        continue
                    separator = " ms | " if row.get("mode") == "cart" else " / "
                    self.assertIn(f'{row["p50_ms"]:.1f}{separator}{row["p95_ms"]:.1f}', page)
                    if row.get("mode") == "new":
                        self.assertIn(f'{row["p50_ms"]:.1f} ms', landing)

    def test_discovery(self):
        origin = "https://boxmyagent.com"
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            build.generate(root, origin)
            self.assertIn("boxmyagent", (root / "AGENTS.md").read_text().lower())
            self.assertIn(origin + "/openapi.json", (root / ".well-known/api-catalog").read_text())
            self.assertTrue((root / "share.png").is_file())
            pages = json.loads((root / "docs.json").read_text())
            titles = set()
            descriptions = set()
            ids = {}
            for page in pages:
                path = urlsplit(page["url"]).path.lstrip("/")
                text = (root / path / "index.html").read_text()
                reader = Reader(text)
                ids[path] = reader.ids
                title = re.search("<title>(.*?)</title>", text)[1]
                self.assertNotIn(title, titles)
                titles.add(title)
                self.assertNotIn(reader.meta["description"], descriptions)
                descriptions.add(reader.meta["description"])
                self.assertIn(f'property="og:image" content="{origin}/share.png"', text)
                self.assertIn('name="twitter:card" content="summary_large_image"', text)
                self.assertIn(f'type="text/markdown" href="{page["markdown"]}"', text)
                ld = json.loads(re.search(r'application/ld\+json">(.*?)</script>', text)[1])
                if not path:
                    self.assertEqual(ld["publisher"]["name"], "MVPLAB AI")
                    self.assertIn("boxmyagent", ld["mainEntity"]["codeRepository"])
                else:
                    self.assertEqual(ld["mainEntityOfPage"], page["url"])
            search = json.loads((root / "search.js").read_text().split("=", 1)[1].strip().rstrip(";"))
            for _, _, _, url, _ in search:
                path, _, fragment = url.partition("#")
                self.assertIn(path, ids)
                if fragment:
                    self.assertIn(fragment, ids[path], url)

    def test_verification_files_are_scoped(self):
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp)
            destination = directory / "site"
            destination.mkdir()
            proofs = directory / "proofs"
            proofs.mkdir()
            key = "a" * 32
            (proofs / (key + ".txt")).write_text(key)
            filename = "google0123456789abcdef.html"
            (proofs / filename).write_text("google-site-verification: " + filename)
            build.discovery.verify_ownership(proofs, destination)
            self.assertEqual((destination / (key + ".txt")).read_text(), key)
            self.assertTrue((destination / filename).is_file())
            (proofs / "bad.txt").write_text("unrelated")
            with self.assertRaises(ValueError):
                build.discovery.verify_ownership(proofs, destination)
            self.assertFalse((destination / "bad.txt").exists())

    def test_private_preview(self):
        self.check_build("")

    def test_static_export(self):
        self.check_build("https://preview.invalid")

    def test_repository_pages_match_the_offline_manual(self):
        spec = json.loads((build.PROJECT / "docs/openapi.json").read_text())
        for name, text in build.reference(spec).items():
            path = build.ROOT / "pages" / (name + ".md")
            self.assertTrue(path.is_file(), "Run make docs-reference")
            self.assertEqual(path.read_text(), text, name + " needs make docs-reference")
        for page in (build.ROOT / "pages").glob("*.md"):
            prose = page.read_text().split("```")[::2]
            for url in re.findall(r"\]\(([^)]+)\)", "\n".join(prose)):
                if url.startswith(("https://", "http://", "#")):
                    continue
                target = page.parent / url.partition("#")[0]
                self.assertTrue(target.is_file(), f"{page.stem}: {url}")

    def test_api_field_reference(self):
        spec = json.loads((build.PROJECT / "docs/openapi.json").read_text())
        pages = build.reference(spec)
        models = pages["api-models"]
        for key, schema in spec["components"]["schemas"].items():
            start = f"## {key}\n"
            self.assertIn(start, models)
            fields = models.split(start, 1)[1].split("\n## ", 1)[0]
            for name in schema.get("properties", {}):
                self.assertIn(f"`{name}`", fields)
        self.assertIn("api-models.md#job", pages["api-runs"])
        self.assertIn("`first_available_seq`", pages["api-runs"])
        self.assertIn("`next_seq`", pages["api-runs"])
        self.assertIn("`timeout`", models)
        self.assertIn("maximum 60", models)
        self.assertNotIn("['integer', 'null']", models)

    def test_local_only_default(self):
        with tempfile.TemporaryDirectory() as directory:
            for value in (
                "http://example.org",
                "https://user@example.org",
                "https://example.org/sub",
            ):
                with self.assertRaises(ValueError):
                    build.generate(Path(directory), value)

    def test_unsafe_links_and_markup(self):
        for target in ("javascript:alert(1)", "../.env", "//remote.invalid"):
            with self.assertRaises(ValueError):
                build.target(target, "")
        self.assertNotIn("<script>", build.inline("<script>alert(1)</script>", ""))


if __name__ == "__main__":
    unittest.main()
