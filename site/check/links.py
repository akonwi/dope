#!/usr/bin/env python3
"""Check local links and fragments as a static host serves the export."""
import sys
from html.parser import HTMLParser
from pathlib import Path
from urllib.parse import unquote, urljoin, urlsplit


class Page(HTMLParser):
    def __init__(self, path):
        super().__init__(convert_charrefs=True)
        self.ids = set()
        self.targets = []
        self.feed(path.read_text(encoding="utf-8"))
        self.close()

    def handle_starttag(self, tag, attrs):
        for key, value in attrs:
            if key == "id" and value:
                self.ids.add(value)
            if key in {"href", "src"} and value:
                self.targets.append(value)


def main(root):
    root = root.resolve()
    pages = {file: Page(file) for file in sorted(root.rglob("*.html"))}
    for required in ("index.html", "docs/index.html", "404.html"):
        if root / required not in pages:
            sys.exit(f"Missing {required}; run dope export first.")
    errors = []
    checked = 0
    base = "https://export.invalid/"
    for source, page in pages.items():
        route = source.relative_to(root).as_posix().removesuffix("index.html")
        for target in page.targets:
            url = urlsplit(urljoin(base + route, target))
            if url.scheme != "https" or url.netloc != "export.invalid":
                continue
            checked += 1
            path = (root / unquote(url.path).lstrip("/")).resolve()
            if path.is_dir():
                path /= "index.html"
            if not path.is_relative_to(root) or not path.is_file():
                errors.append(f"{route or '/'}: {target}: missing file")
            elif url.fragment and path in pages and unquote(url.fragment) not in pages[path].ids:
                errors.append(f"{route or '/'}: {target}: missing fragment")
    if errors:
        sys.exit("\n".join(errors))
    print(f"Checked {checked} local links and assets across {len(pages)} HTML files.")


if __name__ == "__main__":
    main(Path(sys.argv[1]) if len(sys.argv) > 1 else Path(__file__).resolve().parents[1] / "dist")
