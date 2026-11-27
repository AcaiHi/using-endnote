#!/usr/bin/env python3
"""Check Windows environment prerequisites for EndNote 2025 pywinauto automation."""

import os
import platform
import subprocess
import sys

DEFAULT_ENDNOTE_PATHS = [
    r"C:\Program Files (x86)\EndNote 2025\EndNote.exe",
    r"C:\Program Files\EndNote 2025\EndNote.exe",
    r"C:\Program Files (x86)\EndNote 21\EndNote.exe",
    r"C:\Program Files\EndNote 21\EndNote.exe",
]


def find_endnote_exe() -> str | None:
    env_path = os.environ.get("ENDNOTE_EXE")
    if env_path and os.path.isfile(env_path):
        return env_path
    for p in DEFAULT_ENDNOTE_PATHS:
        if os.path.isfile(p):
            return p
    return None


def find_running_endnote() -> list[str]:
    try:
        out = subprocess.check_output(
            ["tasklist", "/FI", "IMAGENAME eq EndNote.exe", "/FO", "CSV", "/NH"],
            text=True,
            encoding="utf-8",
            errors="replace",
        )
    except Exception:
        return []
    pids = []
    for line in out.splitlines():
        if "EndNote.exe" in line:
            parts = [s.strip('"') for s in line.split(",")]
            if len(parts) >= 2:
                pids.append(f"PID={parts[1]}")
    return pids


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
