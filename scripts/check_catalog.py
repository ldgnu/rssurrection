#!/usr/bin/env python3
"""Verifica que los feeds del catálogo respondan y sean XML.

Uso: python3 scripts/check_catalog.py
Lee candidates.json (lista de {name,url,category,tags}) y escribe catalog.json
solo con los que devuelven 200 y contenido XML/RSS.
"""
import json
import sys
import concurrent.futures as cf
import urllib.request
import urllib.error

UA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15"


def probe(item):
    url = item["url"]
    req = urllib.request.Request(url, headers={"User-Agent": UA, "Accept": "application/rss+xml, application/atom+xml, application/xml, text/xml, */*"})
    try:
        with urllib.request.urlopen(req, timeout=12) as r:
            head = r.read(2048)
            ctype = (r.headers.get("Content-Type") or "").lower()
            ok = r.status == 200 and (b"<rss" in head or b"<feed" in head or b"<?xml" in head or "xml" in ctype)
            return item, ok, r.status, ctype[:40], len(head)
    except urllib.error.HTTPError as e:
        return item, False, e.code, "http-error", 0
    except Exception as e:
        return item, False, 0, type(e).__name__, 0


def main():
    files = sys.argv[1:] or ["candidates.json"]
    items = []
    for f in files:
        items.extend(json.load(open(f)))
    ok, bad = [], []
    with cf.ThreadPoolExecutor(max_workers=12) as ex:
        for item, good, status, ctype, n in ex.map(probe, items):
            (ok if good else bad).append((item, status, ctype))
    print(f"ok: {len(ok)} | caídos: {len(bad)}")
    for item, status, ctype in bad:
        print(f"  ✗ {status:>4} {ctype:<22} {item['url']}")
    json.dump([i for i, _, _ in ok], open("catalog.json", "w"), ensure_ascii=False, indent=1)
    print("escrito catalog.json")


if __name__ == "__main__":
    main()
