# Documentation website

BoxMyAgent’s homepage and documentation work offline. The root page compares the original and corrected cart calculations in your browser. The interactive XML sample is illustrative. The quickstart runs the real checkout against a configured controller.

## Build and test privately

Use Python 3.10 or later. No package installation, account, build service or network connection is required. From the repository root, run the following commands.

```sh
make docs
make docs-test
python3 -m http.server --bind 127.0.0.1 --directory bin/docs 8200
```

Open the loopback server in your browser for the homepage, or visit `/docs/` for the reference. You can also open `bin/docs/index.html` directly. Search with the slash key or Command/Ctrl + K. Use the copy control for individual samples or copy the whole page as Markdown. The private build sends no third-party requests. It includes noindex directives and a deny-all robots file. Keep it behind access control. Crawler instructions cannot protect private files.

## Maintain the reference

The site builds [the contributor roadmap](../ROADMAP.md) from the repository root. Edit that file once for GitHub, the website and the offline handbook. Use `website/pages/name.md` links to handbook pages from the roadmap, `../../ROADMAP.md` in the other direction, and full HTTPS links for issues and milestones. When a task closes, update the starter list and the README together.

- Edit source pages in `website/pages/`. Use one title, a short introductory paragraph and descriptive second-level headings. The small renderer supports paragraphs, flat lists, inline code, emphasis with double asterisks, fenced code, simple tables, and local Markdown links by filename. Use one source line per paragraph or list item. Embed no HTML. Use the existing architecture drawing or a reviewed SVG under `pages/figures/` for diagrams. Link to `../../docs/openapi.json` in page sources so both GitHub and the site can resolve the contract.
- Add pages to `NAV` in `build.py`. Use durable slugs. Keep linked guides and examples current when changing the CLI. Run the tests before pushing.
- Edit the controller's `docs/openapi.json` when API routes change. Run `make docs-reference` after changing the contract or its renderer. Commit the five matching route groups and the data model chapter under `website/pages/api-*.md` so GitHub readers and local builds use the same schema. Avoid editing these six generated pages by hand. The self-hosted site reads the live contract during generation. The test checks every operation and generated link.
- See `bin/docs/llms.txt` for concise navigation, `llms-full.txt` for all articles, `docs.json` for page metadata and `openapi.json` for the machine-readable API. Each page has a sibling `index.md`. Keep credentials, real customer data, private infrastructure details and operator logs out of published examples.

## Add or update a diagram

Use a descriptive lowercase filename with hyphens. Give the SVG a viewBox, a title, a description and readable labels at article width. Keep all resources local. Avoid scripts, external fonts and embedded third-party content. Add the figure beside the decision it explains and link it from [the diagram library](pages/diagrams.md).

Write the image on its own line. Immediately below it, add one plain-text sentence that explains what the reader should do with the result. Leave a blank line after the caption. The renderer adds a full-size link for readers on narrow screens.

```md
![The two tests check free shipping and a fee of three.](figures/cart-total.svg)
A fixed surcharge would repair the paid order and break the free one.
```

## Maintain the demo library

The checked-in media runs without a video service. The [catalog](../demos/catalog.json) supplies the website players, filters, chapter times and transcripts. The [Markdown library](pages/demos.md) provides the same sections for repository search, assistive tools and agent retrieval. Keep the headings in the same order as the catalog groups.

Each player offers **MP4**, **Captions** and **Terminal recording**. The MP4 adds motion, annotations and sound effects without vocals. Long idle periods are compressed for viewing. Only the opening of the 42-second `first-run` video shows a live browser interaction with the cart. The rest of the series shows verified terminal work. Check each capture label for the scope of the evidence. Some clips run controlled fixtures or replay previously recorded hardware checks.

The downloadable `.cast` file covers the terminal portion only. It records the Bash commands as submitted and the actual output captured through a pseudoterminal (PTY). Commands appear together without simulated typing. Setup is omitted and private IDs are shortened consistently within each recording. The terminal timeline can differ from the annotated video. Use the guide for prerequisites and cleanup before trying commands on your own system.

1. Record a focused task using the linked guide. Keep commands and outputs together. Omit credentials and private setup, shorten changing IDs consistently, and verify the recorded results. Mark fixtures and archived measurements in the capture label.
2. Add a permanent lowercase ID and a guide slug to the catalog. Set the evidence path relative to the repository root. Times use two-digit minutes and seconds. Each step must start where its visible example begins.
3. Supply four files under `demos/` with the same ID. Use H.264 video with front-loaded metadata in `.mp4`, a 16:9 JPEG still in `.jpg`, matching WebVTT cues in `.vtt` and an Asciicast v2 recording in `.cast`. The recording contains a UTF-8 JSON header followed by one timed JSON event per line. The exporter copies the media byte for byte.
4. Update the [repository transcripts](../demos/README.md), the [Markdown library](pages/demos.md) and the [README links](../README.md). The guide player is added automatically. Keep full copyable setup, safety checks and cleanup in the guide.
5. Run `make docs docs-test`. The tests check each recording's header, event order, output and exact exported bytes. Check the actual media in a browser with the network off. Open the library, filter by topic, play the result, seek from the transcript and download the terminal recording. Follow the full guide link and repeat at phone width.

## Inspect a prospective public export locally

```sh
python3 -B website/build.py --origin https://preview.invalid
```

The optional HTTPS origin produces a separate `bin/web-export` tree with clean directory routes, canonical URLs, a sitemap and structured article metadata. This command creates only local files. The reserved example origin cannot be used for a real site. Serve directory indexes and the Markdown alternates without SPA rewrites.

Keep release and hosting decisions separate from building the site. Before any authorized deployment, review the exact exported files, links, source access, name, canonical origin and discoverability settings. Never expose a checkout, the entire `bin/` directory, service configuration or the controller API as part of the docs host.

## Deploy the public handbook

The docs Worker serves [boxmyagent.com](https://boxmyagent.com/). It redirects the www alias to the same path on the apex domain. The installer hostname is a different deployment. This site serves documentation only. Keep the controller and all operator credentials off this host.

Use a clean checkout with a new output directory. Set `PROOFS` to the external directory containing only the two public ownership challenges. Keep the original Google Search Console HTML verification file and the IndexNow key file in place on every deployment. Recover the existing public files from the current site or the maintainer backup if necessary. The builder checks names and contents before copying them.

```sh
make docs-test
node --test website/worker.test.mjs
python3 -B website/build.py --origin https://boxmyagent.com --proofs "$PROOFS"
wrangler deploy --dry-run -c website/wrangler.jsonc
wrangler deploy -c website/wrangler.jsonc
```

Review the dry run and select the account that owns the exact zone before deploying. Only `bin/web-export` belongs in the asset bundle. The script sends a real 404 for missing assets and supports video range requests. It returns the matching Markdown article when a client prefers `text/markdown`. HTML and Markdown share a canonical URL. The static API catalog describes the software that runs on a separate controller.

After deployment, run the live website check in GitHub Actions. Confirm that both challenges still resolve, check the sitemap in Google Search Console and submit changed canonical URLs to IndexNow. A crawler's ability to download a page does not guarantee search indexing or an AI citation.
