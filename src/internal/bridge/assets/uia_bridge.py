#!/usr/bin/env python3
"""Minimal Windows UIA/Win32 bridge for EndNote 2025 Find Full Text.

Invoked by `endnote-ctl run` on Windows after Go handles RIS pre-checking,
environment discovery, and post-run PDF/DOI diff reporting.
"""

import argparse
import ctypes
import glob
import os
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
        fallback = None
        for w in safe_windows():
            try:
                if not w.is_visible() or not w.class_name().startswith("Afx:"):
                    continue
                title = w.window_text().strip()
                if not title or title == "com.endnote.async_tasks":
                    continue
                if w.process_id() == proc.pid:
                    return (w.process_id(), w.handle)
                if "EndNote" in title or title.lower().endswith(".enl"):
                    fallback = (w.process_id(), w.handle)
            except Exception:
                pass
        return fallback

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
                if w.is_visible() and w.handle != main_hwnd and "Update" in w.window_text():
                    u_upd = UIAWrapper(UIAElementInfo(w.handle))
                    for btn in u_upd.descendants(control_type="Button"):
                        if any(k in btn.window_text() for k in ("Cancel", "Remind", "Ignore", "Close", "Skip")):
                            btn.invoke()
                            time.sleep(0.5)
                            break
            except Exception:
                pass

    def refresh_main_hwnd(target_name: str | None = None) -> int:
        fallback = None
        target_lower = target_name.lower() if target_name else None
        for w in safe_windows(pid):
            try:
                if not w.is_visible() or not w.class_name().startswith("Afx:"):
                    continue
                title = w.window_text().strip()
                if not title or title == "com.endnote.async_tasks":
                    continue
                if target_lower and target_lower in title.lower():
                    return w.handle
                if fallback is None:
                    fallback = w.handle
            except Exception:
                pass
        return fallback if fallback is not None else main_hwnd

    def list_menu_items():
        out = []
        for w in safe_windows(pid):
            try:
                if not w.is_visible() or w.class_name().startswith("UAC"):
                    continue
                if w.handle != main_hwnd and w.class_name().startswith("Afx:") and w.window_text().strip():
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

    def wait_for_control(root_uia, control_type: str, automation_id: str, timeout_s: float = 10.0):
        def _probe():
            for ctrl in root_uia.descendants(control_type=control_type):
                try:
                    if ctrl.automation_id() == automation_id:
                        return ctrl
                except Exception:
                    pass
            return None

        ctrl = wait_until(_probe, timeout_s=timeout_s, interval_s=0.25)
        if ctrl is None:
            raise RuntimeError(f"Timed out waiting for {control_type} automation_id={automation_id!r}.")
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
                if not w.is_visible() or w.handle == main_hwnd or w.class_name().startswith("UAC"):
                    continue
                if w.class_name().startswith("Afx:") and w.window_text().strip():
                    continue
                u32.PostMessageW(w.handle, WM_CLOSE, 0, 0)
            except Exception:
                pass
        time.sleep(0.5)

    def shutdown_endnote() -> None:
        for w in safe_windows(pid):
            try:
                if w.is_visible() and w.class_name().startswith("Afx:"):
                    u32.PostMessageW(w.handle, WM_CLOSE, 0, 0)
            except Exception:
                pass
        if main_hwnd:
            u32.PostMessageW(main_hwnd, WM_CLOSE, 0, 0)

        def _closed_or_dismiss():
            if proc.poll() is not None:
                return True
            for w in safe_windows(pid):
                try:
                    if w.is_visible() and w.handle != main_hwnd and w.class_name() == "#32770":
                        u_dlg = UIAWrapper(UIAElementInfo(w.handle))
                        for btn in u_dlg.descendants(control_type="Button"):
                            if any(k in btn.window_text() for k in ("Don't Save", "No", "Close", "OK", "Cancel")):
                                btn.invoke()
                                break
                        else:
                            u32.PostMessageW(w.handle, WM_CLOSE, 0, 0)
                except Exception:
                    pass
            return False

        wait_until(_closed_or_dismiss, timeout_s=8.0, interval_s=0.5)

    try:
        time.sleep(2.0)
        dismiss_modals()
        u32.ShowWindow(main_hwnd, SW_MAXIMIZE)

        def _has_english_ui():
            names = {text for text, _l, _t, _c in list_menu_items()}
            if "File" in names or "References" in names:
                return True
            u_m = UIAWrapper(UIAElementInfo(main_hwnd))
            return any(c.window_text() == "Create a new library" for c in u_m.descendants(control_type="Button"))

        if not wait_until(_has_english_ui, timeout_s=10.0, interval_s=0.5):
            visible = sorted({text for text, _l, _t, _c in list_menu_items() if text})
            raise RuntimeError(
                "English EndNote UI not detected ('File'/'References' menu missing). "
                f"Currently only English EndNote 2025 UI is supported. Detected: {visible[:15]}"
            )

        # Step 1: Create isolated .enl library
        u_main = UIAWrapper(UIAElementInfo(main_hwnd))
        create_btns = [c for c in u_main.descendants(control_type="Button") if c.window_text() == "Create a new library"]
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
        u32.PostMessageW(save_dlg.handle, WM_COMMAND, CID_SAVE_BUTTON, save_btn.handle)

        if not wait_until(lambda: os.path.exists(enl_abs), timeout_s=15.0, interval_s=0.5):
            raise RuntimeError(f"Failed to create library file: {enl_abs}")
        enl_basename = os.path.basename(enl_abs)
        enl_stem = os.path.splitext(enl_basename)[0]

        def _find_new_lib_hwnd():
            for w in safe_windows(pid):
                try:
                    if not w.is_visible() or not w.class_name().startswith("Afx:"):
                        continue
                    title = w.window_text().strip().lower()
                    if enl_basename.lower() in title or (enl_stem.lower() in title and w.handle != main_hwnd):
                        return w.handle
                except Exception:
                    pass
            return None

        new_hwnd = wait_until(_find_new_lib_hwnd, timeout_s=12.0, interval_s=0.35)
        main_hwnd = new_hwnd if new_hwnd else refresh_main_hwnd(enl_basename)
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
            u32.PostMessageW(imp_dlg.handle, WM_COMMAND, (0 << 16) | CID_IMPORT_CHOOSE, choose_btn.handle)

            open_dlg = wait_for_dialog({main_hwnd, imp_dlg.handle}, timeout_s=12.0)
            if not open_dlg:
                raise RuntimeError("Choose File dialog did not appear.")

            open_w = app_w32.window(handle=open_dlg.handle)
            open_w.child_window(control_id=CID_OPEN_FILE_EDIT, class_name="Edit").set_edit_text(ris_abs)
            u32.PostMessageW(open_dlg.handle, WM_COMMAND, 1, 0)
            wait_until(lambda: not open_w.exists(), timeout_s=8.0, interval_s=0.25)

            import_btn = imp_dlg.child_window(control_id=CID_IMPORT_OK)
            u32.PostMessageW(imp_dlg.handle, WM_COMMAND, CID_IMPORT_OK, import_btn.handle)
            wait_until(lambda: not imp_dlg.exists(), timeout_s=20.0, interval_s=0.5)
            close_popups()
            print(f"Imported RIS: {ris_abs}", flush=True)

        # Step 3: Select all imported rows via cross-process LVM_SETITEMSTATE
        mw = app_w32.window(handle=main_hwnd)

        def _find_populated_lv():
            for c in mw.descendants():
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
            matches = sorted(
                [
                    (left, ctrl)
                    for text, left, _t, ctrl in list_menu_items()
                    if text == "Find Full Text" and left > fft1_left + 40
                ],
                key=lambda item: item[0],
            )
            return matches[-1][1] if matches else None

        fft_sub = wait_until(_find_submenu_fft, timeout_s=8.0, interval_s=0.35)
        if fft_sub is None:
            print("[WARN] Submenu Find Full Text not found to the right; falling back.", flush=True)
            fft_sub = wait_for_menu_item("Find Full Text", timeout_s=5.0, pick_rightmost=True)
        print(f"Invoking Find Full Text submenu (left={fft_sub.rectangle().left}, enabled={fft_sub.is_enabled()})", flush=True)
        threading.Thread(target=fft_sub.invoke, daemon=True).start()
        time.sleep(2.5)
        close_popups()

        # Step 5: Poll TreeView until Searching... finishes
        def _find_fft_tv():
            for c in mw.descendants():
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
            if tv is not None:
                try:
                    ffs = [r for r in tv.roots() if "Find Full Text" in r.text()]
                    if ffs:
                        kids = [c.text() for c in ffs[0].children()]
                except Exception as exc:
                    kids = [f"err:{exc}"]
            final_kids = kids
            elapsed = round(time.monotonic() - t0)
            print(f"t={elapsed}s status={kids} pdfs={len(pdfs)}", flush=True)
            if kids:
                seen_fft = True
            if seen_fft and kids and not any("Search" in k for k in kids):
                time.sleep(2.0)
                break
            if not seen_fft and elapsed >= 30:
                print("[WARN] Find Full Text status never appeared in TreeView within 30s.", flush=True)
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
