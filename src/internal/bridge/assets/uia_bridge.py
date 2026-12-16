#!/usr/bin/env python3
"""Minimal Windows UIA/Win32 bridge for EndNote 2025 Find Full Text.

Invoked by `endnote-ctl run` on Windows after Go handles RIS pre-checking,
environment discovery, and post-run PDF/DOI diff reporting.
"""

from __future__ import annotations

import argparse
import ctypes
import glob
import os
import re
import shutil
import struct
import subprocess
import sys
import threading
import time

# Win32 window message constants
WM_CLOSE = 0x0010
WM_COMMAND = 0x0111
SW_MAXIMIZE = 3

# Win32 SysListView32 constants
LVM_GETITEMCOUNT = 0x1004
LVM_SETITEMSTATE = 0x102B
LVM_GETSELECTEDCOUNT = 0x1032
LVIF_STATE = 0x0008
LVIS_SELECTED = 0x0002

# Cross-process virtual memory access flags
PROCESS_VM_OPERATION = 0x0008
PROCESS_VM_READ = 0x0010
PROCESS_VM_WRITE = 0x0020
PROCESS_QUERY_INFORMATION = 0x0400
MEM_COMMIT_RESERVE = 0x3000
MEM_RELEASE = 0x8000
PAGE_READWRITE = 0x04

# EndNote 2025 dialog control IDs
CID_IMPORT_OK = 1
CID_IMPORT_CHOOSE = 1097
CID_IMPORT_OPTION_COMBO = 1124
CID_IMPORT_TEXT_TRANSLATION_COMBO = 1127
CID_OPEN_FILE_EDIT = 1148
CID_SAVE_FILENAME_EDIT = 1001
CID_SAVE_BUTTON = 1

ASYNC_TASKS_TITLE = "com.endnote.async_tasks"
DISMISS_BUTTON_PRIORITY = ("Don't Save", "No", "Close", "OK", "Cancel")


def wait_until(predicate, timeout_s: float, interval_s: float = 0.25):
    """Poll predicate until truthy or timeout expires."""
    deadline = time.monotonic() + timeout_s
    while True:
        result = predicate()
        if result:
            return result
        if time.monotonic() >= deadline:
            return None
        time.sleep(interval_s)


def is_valid_pdf(path: str) -> bool:
    try:
        if os.path.getsize(path) < 1024:
            return False
        with open(path, "rb") as fh:
            return fh.read(5) == b"%PDF-"
    except OSError:
        return False


def is_main_frame_candidate(class_name: str, title: str, is_visible: bool) -> bool:
    """Return True for visible EndNote top-level Afx frames (excluding background async task frames)."""
    cls = class_name or ""
    clean_title = (title or "").strip()
    if not is_visible or not cls.startswith("Afx:"):
        return False
    if not clean_title or clean_title == ASYNC_TASKS_TITLE:
        return False
    return True


def select_main_window_candidate(
    windows: list[tuple[int, int, str, str, bool]],
    launched_pid: int,
) -> tuple[int, int] | None:
    """Pick (pid, hwnd) from (pid, hwnd, class_name, title, is_visible) tuples."""
    fallback = None
    for w_pid, hwnd, class_name, title, is_visible in windows:
        if not is_main_frame_candidate(class_name, title, is_visible):
            continue
        clean_title = (title or "").strip()
        if w_pid == launched_pid:
            return (w_pid, hwnd)
        if "EndNote" in clean_title or clean_title.lower().endswith(".enl"):
            if fallback is None:
                fallback = (w_pid, hwnd)
    return fallback


def select_new_library_hwnd(
    windows: list[tuple[int, str, str, bool]],
    enl_path: str,
    prev_hwnd: int,
    prev_title: str = "",
) -> int | None:
    """Match the isolated .enl window handle without confusing pre-opened libraries.

    Handles both multi-window EndNote startups (auto-opened prior .enl alongside new .enl)
    and clean first-launch startups (in-place frame title change, including hidden .enl extensions).
    """
    enl_basename = os.path.basename(enl_path).lower()
    enl_stem = os.path.splitext(enl_basename)[0]
    prev_title_norm = (prev_title or "").strip().lower()
    base_re = re.compile(rf"(?<![\w-]){re.escape(enl_basename)}(?![\w-])") if enl_basename else None
    stem_re = re.compile(rf"(?<![\w-]){re.escape(enl_stem)}(?![\w-])") if enl_stem else None

    exact_matches: list[tuple[int, int]] = []
    stem_matches: list[tuple[int, int]] = []

    for hwnd, class_name, title, is_visible in windows:
        if not is_main_frame_candidate(class_name, title, is_visible):
            continue
        title_lower = (title or "").strip().lower()
        is_new_or_changed = (hwnd != prev_hwnd) or (title_lower != prev_title_norm)
        if not is_new_or_changed:
            continue
        if base_re and base_re.search(title_lower):
            exact_matches.append((0 if hwnd != prev_hwnd else 1, hwnd))
            continue
        if stem_re and stem_re.search(title_lower):
            stem_matches.append((0 if hwnd != prev_hwnd else 1, hwnd))

    if exact_matches:
        exact_matches.sort(key=lambda item: item[0])
        return exact_matches[0][1]
    if stem_matches:
        stem_matches.sort(key=lambda item: item[0])
        return stem_matches[0][1]
    return None


def resolve_new_library_hwnd(
    windows: list[tuple[int, str, str, bool]],
    enl_path: str,
    prev_hwnd: int,
    prev_title: str = "",
) -> int | None:
    """Resolve the newly created library window, refusing to fall back onto a pre-opened .enl."""
    matched = select_new_library_hwnd(windows, enl_path, prev_hwnd, prev_title)
    if matched is not None:
        return matched
    candidates = [
        (hwnd, (title or "").strip())
        for hwnd, class_name, title, is_visible in windows
        if is_main_frame_candidate(class_name, title, is_visible)
    ]
    if len(candidates) == 1 and not (prev_title or "").strip().lower().endswith(".enl"):
        return candidates[0][0]
    return None


def should_scan_menu_window(
    handle: int,
    main_hwnd: int,
    class_name: str,
    title: str,
    is_visible: bool,
) -> bool:
    """Skip invisible, UAC, and other open .enl library windows when scanning menus."""
    cls = class_name or ""
    if not is_visible or cls.startswith("UAC"):
        return False
    if handle != main_hwnd and cls.startswith("Afx:") and bool((title or "").strip()):
        return False
    return True


def should_close_popup_window(
    handle: int,
    main_hwnd: int,
    class_name: str,
    title: str,
    is_visible: bool,
) -> bool:
    """Close transient popup windows without touching main_hwnd or other open .enl frames."""
    cls = class_name or ""
    if not is_visible or handle == main_hwnd or cls.startswith("UAC"):
        return False
    if cls.startswith("Afx:") and bool((title or "").strip()):
        return False
    return True


def pick_submenu_item(
    menu_items: list[tuple[str, int, int, object]],
    label: str,
    parent_left: int,
    min_x_offset: int = 40,
):
    """Select a cascading submenu item offset horizontally from parent_left.

    Ignores duplicate parent-level items at the same left coordinate (which UIA enumerates
    on both the main frame and popup window). Prefers right-opening submenus, falling back
    to left-flipped submenus if the menu hit the right screen edge.
    """
    right_matches = sorted(
        [
            (left, ctrl)
            for text, left, _top, ctrl in menu_items
            if text == label and left > parent_left + min_x_offset
        ],
        key=lambda item: item[0],
    )
    if right_matches:
        return right_matches[-1][1]

    left_matches = sorted(
        [
            (left, ctrl)
            for text, left, _top, ctrl in menu_items
            if text == label and left < parent_left - min_x_offset
        ],
        key=lambda item: item[0],
    )
    if left_matches:
        return left_matches[0][1]
    return None


def pick_dismiss_button_index(button_labels: list[str]) -> int | None:
    """Return index of the safest dismissal button according to DISMISS_BUTTON_PRIORITY."""
    for keyword in DISMISS_BUTTON_PRIORITY:
        for idx, label in enumerate(button_labels):
            if keyword in (label or ""):
                return idx
    return None


def evaluate_fft_poll(
    seen_fft: bool,
    kids: list[str],
    elapsed_s: float,
    poll_error: bool = False,
    no_status_grace_s: float = 30.0,
) -> tuple[bool, bool, str]:
    """Evaluate one TreeView poll iteration and return (done, next_seen_fft, reason)."""
    if poll_error:
        if not seen_fft and elapsed_s >= no_status_grace_s:
            return (True, seen_fft, "no_status_timeout")
        return (False, seen_fft, "")

    next_seen = seen_fft or bool(kids)
    if next_seen and kids and not any("Search" in k for k in kids):
        return (True, next_seen, "completed")
    if not next_seen and elapsed_s >= no_status_grace_s:
        return (True, next_seen, "no_status_timeout")
    return (False, next_seen, "")


def run_bridge(
    endnote_exe: str,
    ris_paths: list[str],
    enl_path: str,
    out_dir: str | None,
    timeout_s: int,
    overwrite: bool,
    keep_open: bool,
) -> int:
    if not os.path.isfile(endnote_exe):
        print(f"[ERROR] EndNote executable not found: {endnote_exe}", file=sys.stderr)
        return 1

    enl_abs = os.path.abspath(enl_path)
    if not enl_abs.lower().endswith(".enl"):
        print(f"[ERROR] --library path must end with .enl: {enl_abs}", file=sys.stderr)
        return 1
    enl_dir = os.path.dirname(enl_abs)
    data_dir = enl_abs[:-4] + ".Data"

    if os.path.exists(enl_abs) or os.path.exists(data_dir):
        if not overwrite:
            print(f"[ERROR] Library already exists: {enl_abs}. Pass --overwrite to replace it cleanly.", file=sys.stderr)
            return 1
        if os.path.exists(enl_abs):
            os.remove(enl_abs)
        if os.path.exists(data_dir):
            shutil.rmtree(data_dir, ignore_errors=True)
    os.makedirs(enl_dir, exist_ok=True)

    try:
        from pywinauto import Application, Desktop
        from pywinauto.controls.uiawrapper import UIAWrapper
        from pywinauto.uia_element_info import UIAElementInfo
    except ImportError:
        print("[ERROR] pywinauto is not installed. Run: python -m pip install --user pywinauto", file=sys.stderr)
        return 1

    u32 = ctypes.windll.user32
    k32 = ctypes.windll.kernel32
    k32.OpenProcess.restype = ctypes.c_void_p
    k32.VirtualAllocEx.restype = ctypes.c_void_p
    k32.VirtualAllocEx.argtypes = [ctypes.c_void_p, ctypes.c_void_p, ctypes.c_size_t, ctypes.c_uint32, ctypes.c_uint32]
    k32.WriteProcessMemory.argtypes = [ctypes.c_void_p, ctypes.c_void_p, ctypes.c_char_p, ctypes.c_size_t, ctypes.c_void_p]
    k32.VirtualFreeEx.argtypes = [ctypes.c_void_p, ctypes.c_void_p, ctypes.c_size_t, ctypes.c_uint32]
    u32.SendMessageW.argtypes = [ctypes.c_void_p, ctypes.c_uint, ctypes.c_ssize_t, ctypes.c_ssize_t]
    u32.SendMessageW.restype = ctypes.c_ssize_t
    u32.PostMessageW.argtypes = [ctypes.c_void_p, ctypes.c_uint, ctypes.c_ssize_t, ctypes.c_ssize_t]
    u32.PostMessageW.restype = ctypes.c_int

    # Launch EndNote with no arguments (passing CJK .enl path on CLI can hang startup)
    proc = subprocess.Popen([endnote_exe])
    print(f"Launched EndNote (PID={proc.pid})", flush=True)

    def safe_windows(target_pid: int | None = None):
        try:
            if target_pid is None:
                return Desktop(backend="win32").windows()
            return Desktop(backend="win32").windows(process=target_pid)
        except Exception:
            return []

    def find_main_window():
        win_tuples = []
        for w in safe_windows():
            try:
                win_tuples.append(
                    (w.process_id(), w.handle, w.class_name() or "", w.window_text() or "", bool(w.is_visible()))
                )
            except Exception:
                pass
        return select_main_window_candidate(win_tuples, proc.pid)

    found = wait_until(find_main_window, timeout_s=50.0, interval_s=1.0)
    if not found:
        print("[ERROR] Timed out waiting for EndNote main window.", file=sys.stderr)
        if proc.poll() is None:
            proc.terminate()
        return 1
    pid, main_hwnd = found

    def dismiss_modals() -> None:
        for w in safe_windows(pid):
            try:
                if w.is_visible() and w.handle != main_hwnd and w.class_name() == "#32770":
                    print(f"Dismissing startup modal: {w.window_text()!r}", flush=True)
                    u32.PostMessageW(w.handle, WM_CLOSE, 0, 0)
                    time.sleep(0.5)
            except Exception:
                pass
        for w in safe_windows(pid):
            try:
                if w.is_visible() and w.handle != main_hwnd and "Update" in (w.window_text() or ""):
                    u_upd = UIAWrapper(UIAElementInfo(w.handle))
                    for btn in u_upd.descendants(control_type="Button"):
                        if any(k in (btn.window_text() or "") for k in ("Cancel", "Remind", "Ignore", "Close", "Skip")):
                            btn.invoke()
                            time.sleep(0.5)
                            break
            except Exception:
                pass

    def list_menu_items():
        out = []
        for w in safe_windows(pid):
            try:
                if not should_scan_menu_window(
                    w.handle,
                    main_hwnd,
                    w.class_name() or "",
                    w.window_text() or "",
                    bool(w.is_visible()),
                ):
                    continue
                uw = UIAWrapper(UIAElementInfo(w.handle))
                for c in uw.descendants(control_type="MenuItem"):
                    r = c.rectangle()
                    if r.width() > 0:
                        out.append((c.window_text(), r.left, r.top, c))
            except Exception:
                pass
        return out

    def wait_for_menu_item(label: str, timeout_s: float = 10.0, pick_rightmost: bool = False):
        def _probe():
            matches = [(left, ctrl) for text, left, _top, ctrl in list_menu_items() if text == label]
            if not matches:
                return None
            matches.sort(key=lambda item: item[0])
            return matches[-1][1] if pick_rightmost else matches[0][1]

        ctrl = wait_until(_probe, timeout_s=timeout_s, interval_s=0.35)
        if ctrl is None:
            visible = sorted({text for text, _l, _t, _c in list_menu_items() if text})
            raise RuntimeError(
                f"Timed out waiting for menu item {label!r} after {timeout_s:.1f}s. Visible: {visible[:15]}"
            )
        return ctrl

    def wait_for_dialog(exclude_handles: set[int], timeout_s: float = 12.0):
        def _probe():
            for w in safe_windows(pid):
                try:
                    if w.is_visible() and w.handle not in exclude_handles and w.class_name() == "#32770":
                        return w
                except Exception:
                    pass
            return None

        return wait_until(_probe, timeout_s=timeout_s, interval_s=0.3)

    def close_popups() -> None:
        for w in safe_windows(pid):
            try:
                if should_close_popup_window(
                    w.handle,
                    main_hwnd,
                    w.class_name() or "",
                    w.window_text() or "",
                    bool(w.is_visible()),
                ):
                    u32.PostMessageW(w.handle, WM_CLOSE, 0, 0)
            except Exception:
                pass
        time.sleep(0.5)

    def shutdown_endnote() -> None:
        closed_hwnds: set[int] = set()
        for w in safe_windows(pid):
            try:
                if w.is_visible() and (w.class_name() or "").startswith("Afx:"):
                    u32.PostMessageW(w.handle, WM_CLOSE, 0, 0)
                    closed_hwnds.add(w.handle)
            except Exception:
                pass
        if main_hwnd and main_hwnd not in closed_hwnds:
            u32.PostMessageW(main_hwnd, WM_CLOSE, 0, 0)

        def _closed_or_dismiss():
            if proc.poll() is not None:
                return True
            for w in safe_windows(pid):
                try:
                    if w.is_visible() and w.handle != main_hwnd and w.class_name() == "#32770":
                        u_dlg = UIAWrapper(UIAElementInfo(w.handle))
                        btns = list(u_dlg.descendants(control_type="Button"))
                        pick_idx = pick_dismiss_button_index([b.window_text() or "" for b in btns])
                        if pick_idx is not None:
                            btns[pick_idx].invoke()
                        else:
                            u32.PostMessageW(w.handle, WM_CLOSE, 0, 0)
                except Exception:
                    pass
            return False

        if not wait_until(_closed_or_dismiss, timeout_s=8.0, interval_s=0.5) and proc.poll() is None:
            proc.terminate()

    try:
        time.sleep(2.0)
        dismiss_modals()
        u32.ShowWindow(main_hwnd, SW_MAXIMIZE)

        def _has_english_ui():
            names = {text for text, _l, _t, _c in list_menu_items()}
            if "File" in names or "References" in names:
                return True
            try:
                u_m = UIAWrapper(UIAElementInfo(main_hwnd))
                return any(c.window_text() == "Create a new library" for c in u_m.descendants(control_type="Button"))
            except Exception:
                return False

        if not wait_until(_has_english_ui, timeout_s=10.0, interval_s=0.5):
            visible = sorted({text for text, _l, _t, _c in list_menu_items() if text})
            raise RuntimeError(
                "English EndNote UI not detected ('File'/'References' menu missing). "
                f"Currently only English EndNote 2025 UI is supported. Detected: {visible[:15]}"
            )

        prev_main_title = ""
        for w in safe_windows(pid):
            try:
                if w.handle == main_hwnd:
                    prev_main_title = w.window_text() or ""
                    break
            except Exception:
                pass

        # Step 1: Create isolated .enl library
        create_btns = []
        try:
            u_main = UIAWrapper(UIAElementInfo(main_hwnd))
            create_btns = [c for c in u_main.descendants(control_type="Button") if c.window_text() == "Create a new library"]
        except Exception:
            create_btns = []
        if create_btns:
            threading.Thread(target=create_btns[0].invoke, daemon=True).start()
        else:
            threading.Thread(target=wait_for_menu_item("File").invoke, daemon=True).start()
            threading.Thread(target=wait_for_menu_item("New...").invoke, daemon=True).start()

        save_dlg = wait_for_dialog({main_hwnd}, timeout_s=12.0)
        if not save_dlg:
            raise RuntimeError("New Reference Library dialog did not appear.")

        app_w32 = Application(backend="win32").connect(process=pid)
        save_w = app_w32.window(handle=save_dlg.handle)
        save_edit = save_w.child_window(control_id=CID_SAVE_FILENAME_EDIT, class_name="Edit")
        save_edit.wait("exists", timeout=10)
        save_edit.set_edit_text(enl_abs)
        save_btn = save_w.child_window(control_id=CID_SAVE_BUTTON, class_name="Button")
        save_btn.wait("exists", timeout=5)
        u32.PostMessageW(save_dlg.handle, WM_COMMAND, CID_SAVE_BUTTON, save_btn.handle)

        if not wait_until(lambda: os.path.exists(enl_abs), timeout_s=15.0, interval_s=0.5):
            raise RuntimeError(f"Failed to create library file: {enl_abs}")
        enl_basename = os.path.basename(enl_abs)

        def _window_tuples_pid():
            win_tuples = []
            for w in safe_windows(pid):
                try:
                    win_tuples.append(
                        (w.handle, w.class_name() or "", w.window_text() or "", bool(w.is_visible()))
                    )
                except Exception:
                    pass
            return win_tuples

        new_hwnd = wait_until(
            lambda: select_new_library_hwnd(_window_tuples_pid(), enl_abs, main_hwnd, prev_main_title),
            timeout_s=12.0,
            interval_s=0.35,
        )
        if new_hwnd is None:
            new_hwnd = resolve_new_library_hwnd(_window_tuples_pid(), enl_abs, main_hwnd, prev_main_title)
        if new_hwnd is None:
            raise RuntimeError(
                f"Could not lock onto newly created isolated library window for {enl_basename!r}; "
                "aborting to avoid touching any pre-opened library."
            )
        main_hwnd = new_hwnd
        u32.ShowWindow(main_hwnd, SW_MAXIMIZE)
        close_popups()
        print(f"Created isolated library: {enl_abs}", flush=True)

        # Step 2: Import each .ris file via File -> Import -> File...
        for ris in ris_paths:
            ris_abs = os.path.abspath(ris)
            threading.Thread(target=wait_for_menu_item("File").invoke, daemon=True).start()
            threading.Thread(target=wait_for_menu_item("Import").invoke, daemon=True).start()
            threading.Thread(target=wait_for_menu_item("File...").invoke, daemon=True).start()

            imp_dlg = app_w32.window(title="Import File", class_name="#32770")
            imp_dlg.wait("exists", timeout=12)
            opt = imp_dlg.child_window(control_id=CID_IMPORT_OPTION_COMBO, class_name="ComboBox")
            tt = imp_dlg.child_window(control_id=CID_IMPORT_TEXT_TRANSLATION_COMBO, class_name="ComboBox")
            for text in opt.item_texts():
                if "Reference Manager (RIS)" in text:
                    opt.select(text)
                    break
            for text in tt.item_texts():
                if "UTF-8" in text:
                    tt.select(text)
                    break

            choose_btn = imp_dlg.child_window(control_id=CID_IMPORT_CHOOSE)
            choose_btn.wait("exists", timeout=5)
            u32.PostMessageW(imp_dlg.handle, WM_COMMAND, (0 << 16) | CID_IMPORT_CHOOSE, choose_btn.handle)

            open_dlg = wait_for_dialog({main_hwnd, imp_dlg.handle}, timeout_s=12.0)
            if not open_dlg:
                raise RuntimeError("Choose File dialog did not appear.")

            open_w = app_w32.window(handle=open_dlg.handle)
            open_w.child_window(control_id=CID_OPEN_FILE_EDIT, class_name="Edit").set_edit_text(ris_abs)
            u32.PostMessageW(open_dlg.handle, WM_COMMAND, 1, 0)
            wait_until(lambda: not open_w.exists(), timeout_s=8.0, interval_s=0.25)

            import_btn = imp_dlg.child_window(control_id=CID_IMPORT_OK)
            import_btn.wait("exists", timeout=5)
            u32.PostMessageW(imp_dlg.handle, WM_COMMAND, CID_IMPORT_OK, import_btn.handle)
            wait_until(lambda: not imp_dlg.exists(), timeout_s=20.0, interval_s=0.5)
            close_popups()
            print(f"Imported RIS: {ris_abs}", flush=True)

        # Step 3: Select all imported rows via cross-process LVM_SETITEMSTATE
        mw = app_w32.window(handle=main_hwnd)

        def _find_populated_lv():
            try:
                children = mw.descendants()
            except Exception:
                return None
            for c in children:
                try:
                    if c.class_name() == "SysListView32" and c.is_visible():
                        if u32.SendMessageW(c.handle, LVM_GETITEMCOUNT, 0, 0) > 0:
                            return c
                except Exception:
                    pass
            return None

        lv = wait_until(_find_populated_lv, timeout_s=12.0, interval_s=0.5)
        if lv is None:
            raise RuntimeError("No references found in EndNote ListView after import.")

        cnt = u32.SendMessageW(lv.handle, LVM_GETITEMCOUNT, 0, 0)
        hp = k32.OpenProcess(
            PROCESS_VM_OPERATION | PROCESS_VM_READ | PROCESS_VM_WRITE | PROCESS_QUERY_INFORMATION,
            False,
            pid,
        )
        mem = k32.VirtualAllocEx(hp, None, 128, MEM_COMMIT_RESERVE, PAGE_READWRITE)
        try:
            lvitem = struct.pack("<IiiII", LVIF_STATE, 0, 0, LVIS_SELECTED, LVIS_SELECTED) + b"\0" * 100
            k32.WriteProcessMemory(hp, mem, lvitem, len(lvitem), None)
            u32.SendMessageW(lv.handle, LVM_SETITEMSTATE, -1, mem)
        finally:
            k32.VirtualFreeEx(hp, mem, 0, MEM_RELEASE)
            k32.CloseHandle(hp)
        sel = wait_until(lambda: u32.SendMessageW(lv.handle, LVM_GETSELECTEDCOUNT, 0, 0), timeout_s=5.0) or 0
        print(f"Selected {sel}/{cnt} references", flush=True)

        # Step 4: References -> Find Full Text -> Find Full Text
        threading.Thread(target=wait_for_menu_item("References").invoke, daemon=True).start()
        time.sleep(1.0)
        fft1 = wait_for_menu_item("Find Full Text", pick_rightmost=False)
        fft1_left = fft1.rectangle().left
        print(f"Invoking Find Full Text menu (left={fft1_left}, enabled={fft1.is_enabled()})", flush=True)
        threading.Thread(target=fft1.invoke, daemon=True).start()
        time.sleep(1.0)

        def _find_submenu_fft():
            return pick_submenu_item(list_menu_items(), "Find Full Text", fft1_left)

        fft_sub = wait_until(_find_submenu_fft, timeout_s=8.0, interval_s=0.35)
        if fft_sub is None:
            print("[WARN] Submenu Find Full Text not found on first attempt; retrying parent menu item.", flush=True)
            threading.Thread(target=fft1.invoke, daemon=True).start()
            time.sleep(1.0)
            fft_sub = wait_until(_find_submenu_fft, timeout_s=5.0, interval_s=0.35)
        if fft_sub is None:
            raise RuntimeError("Cascading 'Find Full Text' submenu did not open horizontally offset from parent.")
        print(f"Invoking Find Full Text submenu (left={fft_sub.rectangle().left}, enabled={fft_sub.is_enabled()})", flush=True)
        threading.Thread(target=fft_sub.invoke, daemon=True).start()
        time.sleep(2.5)
        close_popups()

        # Step 5: Poll TreeView until Searching... finishes
        def _find_fft_tv():
            try:
                children = mw.descendants()
            except Exception:
                return None
            for c in children:
                try:
                    if c.class_name() == "SysTreeView32" and c.is_visible():
                        if any("Find Full Text" in r.text() for r in c.roots()):
                            return c
                except Exception:
                    pass
            return None

        tv = wait_until(_find_fft_tv, timeout_s=15.0, interval_s=0.5)
        t0 = time.monotonic()
        seen_fft = False
        final_kids: list[str] = []
        while time.monotonic() - t0 < timeout_s:
            pdfs = glob.glob(os.path.join(data_dir, "PDF", "**", "*.pdf"), recursive=True)
            kids: list[str] = []
            poll_error = False
            if tv is None:
                tv = _find_fft_tv()
            if tv is not None:
                try:
                    ffs = [r for r in tv.roots() if "Find Full Text" in r.text()]
                    if ffs:
                        kids = [c.text() for c in ffs[0].children()]
                except Exception as exc:
                    poll_error = True
                    kids = [f"err:{exc}"]
                    tv = None
            if not poll_error:
                final_kids = kids
            elapsed_f = time.monotonic() - t0
            elapsed = round(elapsed_f)
            print(f"t={elapsed}s status={kids} pdfs={len(pdfs)}", flush=True)
            done, seen_fft, reason = evaluate_fft_poll(seen_fft, kids, elapsed_f, poll_error=poll_error)
            if done:
                if reason == "no_status_timeout":
                    if not pdfs:
                        raise RuntimeError("Find Full Text status never appeared in TreeView within 30s and no PDFs were written.")
                    print("[WARN] Find Full Text status never appeared in TreeView within 30s, but PDFs exist.", flush=True)
                else:
                    time.sleep(2.0)
                break
            time.sleep(3.0)

        raw_pdfs = sorted(glob.glob(os.path.join(data_dir, "PDF", "**", "*.pdf"), recursive=True))
        valid_pdfs = [p for p in raw_pdfs if is_valid_pdf(p)]
        print(f"=== Find Full Text Finished: {len(valid_pdfs)}/{len(raw_pdfs)} valid PDFs (status={final_kids}) ===", flush=True)

        if out_dir and valid_pdfs:
            os.makedirs(out_dir, exist_ok=True)
            for p in valid_pdfs:
                base = os.path.basename(p)
                dst = os.path.join(out_dir, base)
                idx = 1
                while os.path.exists(dst):
                    stem, ext = os.path.splitext(base)
                    dst = os.path.join(out_dir, f"{stem}_{idx}{ext}")
                    idx += 1
                shutil.copy2(p, dst)
                print(f"  Copied -> {dst} ({os.path.getsize(dst) // 1024} KB)", flush=True)
        return 0
    finally:
        if not keep_open:
            shutdown_endnote()


def main(argv: list[str] | None = None) -> int:
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8")
    parser = argparse.ArgumentParser(description="Minimal Windows UIA bridge for EndNote 2025 Find Full Text.")
    parser.add_argument("--endnote-exe", required=True, help="Resolved path to EndNote.exe.")
    parser.add_argument("--library", required=True, help="Path for isolated .enl library.")
    parser.add_argument("--out-dir", default=None, help="Optional directory to copy verified PDFs into.")
    parser.add_argument("--timeout", type=int, default=360, help="Max seconds to wait for Find Full Text.")
    parser.add_argument("--overwrite", action="store_true", help="Replace existing --library .enl/.Data.")
    parser.add_argument("--keep-open", action="store_true", help="Leave EndNote open when finished.")
    parser.add_argument("ris_files", nargs="+", help="UTF-8 .ris files to import.")
    args = parser.parse_args(argv)

    return run_bridge(
        endnote_exe=args.endnote_exe,
        ris_paths=args.ris_files,
        enl_path=args.library,
        out_dir=args.out_dir,
        timeout_s=args.timeout,
        overwrite=args.overwrite,
        keep_open=args.keep_open,
    )


if __name__ == "__main__":
    sys.exit(main())
