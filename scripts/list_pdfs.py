#!/usr/bin/env python3
"""Read-only inspector for PDFs downloaded inside an EndNote .enl / .Data/PDF folder."""

import argparse
import glob
import json
import os
import sys

SCRIPT_DIR = os.path.dirname(os.path.abspath(__file__))
if SCRIPT_DIR not in sys.path:
    sys.path.insert(0, SCRIPT_DIR)

from env_utils import is_valid_pdf  # noqa: E402

PUBLISHER_KEYWORDS = (
    "elsevier",
    "sciencedirect",
    "springer",
    "wiley",
    "ieee",
    "informs",
    "acm",
    "taylor",
    "sage",
    "oxford",
)


def resolve_pdf_root(target: str) -> str:
    abs_t = os.path.abspath(target)
    if abs_t.lower().endswith(".enl"):
        return os.path.join(abs_t[:-4] + ".Data", "PDF")
    if os.path.isdir(os.path.join(abs_t, "PDF")):
        return os.path.join(abs_t, "PDF")
    return abs_t


def inspect_pdf(path: str, use_pymupdf: bool) -> dict:
    size = os.path.getsize(path)
    valid = is_valid_pdf(path)

    info = {
        "path": path,
        "name": os.path.basename(path),
        "size_kb": round(size / 1024, 1),
        "valid_pdf": valid,
        "pages": None,
        "publisher": "unknown",
        "preview": "",
    }
    if use_pymupdf and info["valid_pdf"]:
        try:
            import pymupdf  # type: ignore

            doc = pymupdf.open(path)
            info["pages"] = len(doc)
            sample = doc[0].get_text() + ("\n" + doc[1].get_text() if len(doc) > 1 else "")
            low = sample.lower()
            for kw in PUBLISHER_KEYWORDS:
                if kw in low:
                    info["publisher"] = kw
                    break
            first_lines = [ln.strip() for ln in doc[0].get_text().splitlines() if ln.strip()]
            info["preview"] = " | ".join(first_lines[:2])[:120]
            doc.close()
        except Exception as exc:
            info["preview"] = f"pymupdf error: {exc}"
    return info


def main() -> int:
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8")
    parser = argparse.ArgumentParser(description="Inspect PDFs inside an EndNote library without opening EndNote.")
    parser.add_argument("target", help="Path to .enl file, .Data folder, or .Data/PDF folder.")
    parser.add_argument("--json", action="store_true", help="Output machine-readable JSON.")
    args = parser.parse_args()

    pdf_root = resolve_pdf_root(args.target)
    if not os.path.isdir(pdf_root):
        print(f"[ERROR] PDF directory not found: {pdf_root}", file=sys.stderr)
        return 1

    try:
        import pymupdf  # noqa: F401
        has_pymupdf = True
    except ImportError:
        has_pymupdf = False

    paths = sorted(glob.glob(os.path.join(pdf_root, "**", "*.pdf"), recursive=True))
    records = [inspect_pdf(p, has_pymupdf) for p in paths]
    pub_counts: dict[str, int] = {}
    for r in records:
        pub_counts[r["publisher"]] = pub_counts.get(r["publisher"], 0) + 1

    if args.json:
        print(json.dumps({"root": pdf_root, "count": len(records), "publishers": pub_counts, "files": records}, ensure_ascii=False, indent=2))
        return 0

    print(f"PDF root: {pdf_root}")
    print(f"Total PDFs: {len(records)} (valid: {sum(1 for r in records if r['valid_pdf'])})")
    print(f"Publishers: {pub_counts}")
    for r in records:
        tag = "OK" if r["valid_pdf"] else "BAD"
        pg = f"{r['pages']}p" if r["pages"] is not None else "?p"
        print(f"  [{tag}] [{r['publisher']:13s}] {r['size_kb']:7.1f} KB {pg:>4s} | {r['name']}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
