"""Package the built JI2 web console assets.

Run after `npm run build:production` (and `npm run build:preview` when the
offline preview / browser tests are wanted):

    python tools/package.py

Outputs
  ../webui/{index.html,app.js,app.css,theme.js,favicon.svg}
      production assets served by `mtun web` (the only allowlisted routes)
  NOTICE.txt
      regenerated licence notices (also embedded as a comment in index.html)
  dist-demo/JI2-精简正式版-离线UI预览.html
      offline preview with synthetic data; git-ignored, never copied to webui/

The backend does not negotiate gzip and the static allowlist is exactly those
five files, so no precompressed duplicates are written.
"""

from pathlib import Path
import gzip
import json

p = Path(__file__).resolve().parents[1]          # webui-src
out = p.parent                                   # repo root (mtun/)
prod = p / "dist-production"
demo = p / "dist-demo"
web = out / "webui"
web.mkdir(exist_ok=True)

licenses = [
    ("HomeLab OS b128cd8 (original components and tokens)", p / "LICENSE-HOMELAB.txt"),
    ("Kubai icon geometry (static selected SVGs)", p / "LICENSE-KUBAI.txt"),
    ("Preact runtime 10.29.8", p / "node_modules/preact/LICENSE"),
    ("Tailwind CSS 4.3.5", p / "node_modules/tailwindcss/LICENSE"),
]
notice = "\n\n".join(name + "\n" + path.read_text() for name, path in licenses)
notice += (
    "\n\nProduct names and logos remain the property of their respective owners. "
    "Router drawing is a generic schematic, not a device photo. "
    "No external assets or network resources are used."
)

prod_js = (prod / "app.js").read_text()
prod_css = (prod / "app.css").read_text()
demo_js = (demo / "app.js").read_text()
demo_css = (demo / "app.css").read_text()

# 1) the preview fixture must never reach the production bundle
assert not any(
    marker in prod_js
    for marker in [
        "198.51.100.9",
        "192.168.77.106",
        "DEMO-ONLY-DO-NOT-USE",
        "Synthetic demo timeline",
        "MacBook-Pro",
        "MockApi",
        "previewRates",
        "ji2-mock",
    ]
), "demo fixture leaked into the production bundle"
assert "198.51.100.9" in demo_js, "preview bundle is missing its fixture"

# 2) no remote assets / CDN / web fonts / Node runtime in the production bundle
#    Allowed URL prefixes are XML namespaces and the Tailwind licence banner
#    comment; none of them is ever fetched.
ALLOWED_URL_PREFIXES = (
    "http://www.w3.org/",
    "https://www.w3.org/",
    "https://tailwindcss.com",
)
FORBIDDEN_TOKENS = (
    "//cdn", "fonts.googleapis", "unpkg.com", "jsdelivr",
    "process.binding", "__dirname", "XMLHttpRequest", "WebSocket",
    "EventSource", "importScripts", "new Worker", "sendBeacon", "@import",
)
for name, text in (("app.js", prod_js), ("app.css", prod_css)):
    lowered = text.lower()
    for bad in ("http://", "https://") + FORBIDDEN_TOKENS:
        hits = []
        start = 0
        while True:
            i = lowered.find(bad.lower(), start)
            if i < 0:
                break
            start = i + 1
            if bad in ("http://", "https://") and lowered.startswith(ALLOWED_URL_PREFIXES, i):
                continue
            hits.append(text[max(0, i - 40):i + 60])
        assert not hits, f"{name} contains forbidden reference {bad!r}: {hits[:3]}"

# every url() must stay local: fragment reference or data: URI
for name, text in (("app.js", prod_js), ("app.css", prod_css)):
    for i in range(len(text)):
        if text.startswith("url(", i):
            rest = text[i + 4:i + 12].lstrip("\"'")
            assert rest.startswith(("#", "data:")), f"{name}: non-local url() at {i}: {text[i:i + 60]!r}"

# 3) standard JI2 allowlisted resources; strict CSP, every script external
index = (
    '<!doctype html><html lang="zh-CN"><head><meta charset="utf-8">'
    '<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">'
    '<meta name="color-scheme" content="light dark"><title>JI2 · 网关管理</title>'
    '<link rel="icon" type="image/svg+xml" href="/favicon.svg">'
    '<script src="/theme.js"></script><link rel="stylesheet" href="/app.css">'
    '<script defer src="/app.js"></script></head><body><div id="root"></div></body>'
    "<!-- NOTICE\n" + notice + "\n--></html>"
)
theme = (
    'try{document.documentElement.classList.toggle("dark",'
    'localStorage.getItem("ji2-theme")==="dark")}catch(_){}'
)
favicon = (
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 48 48">'
    '<rect x="2" y="2" width="44" height="44" rx="11" fill="#006fff"/>'
    '<path d="M11 27q0 8 6 8t6-8V11h5v16q0 13-11 13T6 27zM33 11h5v29h-5z" fill="#fff"/></svg>'
)

for name, text in (
    ("index.html", index),
    ("app.js", prod_js),
    ("app.css", prod_css),
    ("theme.js", theme),
    ("favicon.svg", favicon),
):
    (web / name).write_text(text)

(p / "NOTICE.txt").write_text(notice)

# 4) offline preview (synthetic data, zero network) stays out of webui/
policy = (
    "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; "
    "img-src data:; font-src data:; connect-src 'none'; base-uri 'none'; "
    "object-src 'none'; form-action 'none'"
)
mockhtml = (
    '<!doctype html><html lang="zh-CN"><head><meta charset="utf-8">'
    '<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">'
    '<meta http-equiv="Content-Security-Policy" content="' + policy + '">'
    '<meta name="color-scheme" content="light dark">'
    "<title>JI2 · 精简正式候选 · 离线预览</title><style>" + demo_css + "</style></head>"
    '<body><div id="root"></div><script>' + demo_js + "</script></body>"
    "<!-- NOTICE\n" + notice + "\n--></html>"
)
demo.mkdir(exist_ok=True)
(demo / "JI2-精简正式版-离线UI预览.html").write_text(mockhtml)

sizes = {}
for f in sorted(web.iterdir()):
    data = f.read_bytes()
    sizes[f.name] = {
        "raw": len(data),
        "gzip": len(gzip.compress(data, mtime=0, compresslevel=9)),
    }
print("Production asset sizes:", json.dumps(sizes, ensure_ascii=False))
print("TOTAL RAW", sum(x["raw"] for x in sizes.values()),
      "TOTAL GZIP", sum(x["gzip"] for x in sizes.values()))
print("Offline preview HTML", len(mockhtml.encode()),
      "gzip", len(gzip.compress(mockhtml.encode(), mtime=0, compresslevel=9)))
