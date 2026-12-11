#!/usr/bin/env python3
"""Shared environment discovery and PDF validation helpers for using-endnote."""

import os
import subprocess

DEFAULT_ENDNOTE_PATHS = [
    r"C:\Program Files (x86)\EndNote 2025\EndNote.exe",
    r"C:\Program Files\EndNote 2025\EndNote.exe",
    r"C:\Program Files (x86)\EndNote 21\EndNote.exe",
    r"C:\Program Files\EndNote 21\EndNote.exe",
]


def find_endnote_exe(env: dict[str, str] | None = None, exists_fn=os.path.isfile) -> str | None:
    """Discover EndNote.exe via ENDNOTE_EXE env override or 4 standard Windows paths."""
    source_env = os.environ if env is None else env
    env_path = source_env.get("ENDNOTE_EXE")
    if env_path and exists_fn(env_path):
        return env_path
    for path in DEFAULT_ENDNOTE_PATHS:
        if exists_fn(path):
            return path
    return None


def find_running_endnote() -> list[str]:
    """Return PID labels for any running EndNote.exe processes on Windows."""
    try:
        out = subprocess.check_output(
            ["tasklist", "/FI", "IMAGENAME eq EndNote.exe", "/FO", "CSV", "/NH"],
            text=True,
            encoding="utf-8",
            errors="replace",
        )
    except Exception:
        return []
    pids: list[str] = []
    for line in out.splitlines():
        if "EndNote.exe" in line:
            parts = [s.strip('"') for s in line.split(",")]
            if len(parts) >= 2 and parts[1]:
                pids.append(f"PID={parts[1]}")
    return pids


def has_running_endnote() -> bool:
    """Return True if any EndNote.exe process is currently running."""
    return len(find_running_endnote()) > 0


def is_valid_pdf(path: str, min_bytes: int = 1024) -> bool:
    """Verify a file is at least min_bytes long and begins with the %PDF- magic header."""
    try:
        if os.path.getsize(path) < min_bytes:
            return False
        with open(path, "rb") as fh:
            return fh.read(5) == b"%PDF-"
    except OSError:
        return False
