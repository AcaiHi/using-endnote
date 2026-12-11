#!/usr/bin/env python3
"""Check Windows environment prerequisites for EndNote 2025 pywinauto automation."""

import os
import platform
import sys

SCRIPT_DIR = os.path.dirname(os.path.abspath(__file__))
if SCRIPT_DIR not in sys.path:
    sys.path.insert(0, SCRIPT_DIR)

from env_utils import find_endnote_exe, find_running_endnote  # noqa: E402


def main() -> int:
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8")

    ok = True
    print(f"OS: {platform.system()} {platform.release()} ({platform.machine()})")
    if platform.system() != "Windows":
        print("[FAIL] EndNote desktop automation requires Windows.")
        return 1

    print(f"Python: {sys.version.split()[0]} ({sys.executable})")

    exe = find_endnote_exe()
    if exe:
        print(f"[OK] EndNote executable: {exe}")
    else:
        print("[FAIL] EndNote executable not found (checked EndNote 2025 / 21 default paths and ENDNOTE_EXE).")
        ok = False

    try:
        import pywinauto  # type: ignore

        print(f"[OK] pywinauto: {pywinauto.__version__}")
    except ImportError:
        print("[FAIL] pywinauto not installed. Run: python -m pip install --user pywinauto")
        ok = False

    try:
        import pymupdf  # type: ignore

        print(f"[OK] pymupdf (optional, for PDF inspection): {pymupdf.__doc__.splitlines()[0] if pymupdf.__doc__ else 'installed'}")
    except ImportError:
        print("[INFO] pymupdf not installed (optional; list_pdfs.py still checks %PDF- header and size).")

    running = find_running_endnote()
    if running:
        print(f"[WARN] EndNote.exe is currently running ({', '.join(running)}). Close it before running find_full_text.py to avoid interfering with open libraries.")
    else:
        print("[OK] No running EndNote.exe process.")

    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
