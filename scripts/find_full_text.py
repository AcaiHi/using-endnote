#!/usr/bin/env python3
"""Non-intrusive EndNote 2025 automation: create isolated .enl, import .ris, run Find Full Text."""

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

# Default EndNote 2025 executable path (override with ENDNOTE_EXE env var)
DEFAULT_ENDNOTE_EXE = r"C:\Program Files (x86)\EndNote 2025\EndNote.exe"

# Win32 window message constants
WM_CLOSE = 0x0010
WM_COMMAND = 0x0111
SW_MAXIMIZE = 3

# Win32 SysListView32 message & state constants
LVM_GETITEMCOUNT = 0x1004
LVM_SETITEMSTATE = 0x102B
LVM_GETSELECTEDCOUNT = 0x1032
LVIF_STATE = 0x0008
LVIS_SELECTED = 0x0002

# Process memory access flags for cross-process LVM_SETITEMSTATE
PROCESS_VM_OPERATION = 0x0008
PROCESS_VM_READ = 0x0010
PROCESS_VM_WRITE = 0x0020
PROCESS_QUERY_INFORMATION = 0x0400
MEM_COMMIT_RESERVE = 0x3000
MEM_RELEASE = 0x8000
PAGE_READWRITE = 0x04

# EndNote 2025 Import File dialog (#32770) control IDs
CID_IMPORT_OK = 1
CID_IMPORT_CHOOSE = 1097
CID_IMPORT_OPTION_COMBO = 1124
CID_IMPORT_TEXT_TRANSLATION_COMBO = 1127
CID_OPEN_FILE_EDIT = 1148

# New Reference Library dialog UIA automation IDs
AID_SAVE_FILENAME_EDIT = "1001"
AID_SAVE_BUTTON = "1"


def inspect_ris_files(ris_paths: list[str]) -> dict:
    total_records = 0
    dois: list[str] = []
    publishers: dict[str, int] = {}
    prefix_map = {
        "10.1007/": "Springer",
        "10.1016/": "Elsevier",
        "10.1109/": "IEEE",
        "10.1145/": "ACM",
        "10.1080/": "Taylor&Francis",
        "10.1287/": "INFORMS",
        "10.1111/": "Wiley",
        "10.1002/": "Wiley",
    }
    for p in ris_paths:
        text = open(p, encoding="utf-8-sig").read()
        total_records += len(re.findall(r"^TY  -", text, re.M))
        for doi in re.findall(r"^DO  -\s*(.+)$", text, re.M):
            d = doi.strip()
            dois.append(d)
            pub = "Other"
            for pref, name in prefix_map.items():
                if d.startswith(pref):
                    pub = name
                    break
            publishers[pub] = publishers.get(pub, 0) + 1
    return {"records": total_records, "dois": len(dois), "publishers": publishers}


def has_running_endnote() -> bool:
    try:
        out = subprocess.check_output(
            ["tasklist", "/FI", "IMAGENAME eq EndNote.exe", "/FO", "CSV", "/NH"],
            text=True,
            encoding="utf-8",
            errors="replace",
        )
        return "EndNote.exe" in out
    except Exception:
        return False


def is_valid_pdf(path: str) -> bool:
    try:
        if os.path.getsize(path) < 1024:
            return False
        with open(path, "rb") as f:
            return f.read(5) == b"%PDF-"
    except OSError:
        return False


def run_endnote_pipeline(
    ris_paths: list[str],
    enl_path: str,
    out_dir: str | None,
    timeout_s: int,
    overwrite: bool,
    keep_open: bool,
) -> int:
    exe = os.environ.get("ENDNOTE_EXE", DEFAULT_ENDNOTE_EXE)
    if not os.path.isfile(exe):
        print(f"[ERROR] EndNote executable not found: {exe}", file=sys.stderr)
        return 1

    if has_running_endnote():
        print("[ERROR] EndNote.exe is already running. Close EndNote first so your open library is not disturbed.", file=sys.stderr)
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

    # Launch EndNote with NO arguments (passing CJK .enl path on CLI can hang startup)
    proc = subprocess.Popen([exe])
    print(f"Launched EndNote (PID={proc.pid})", flush=True)

    pid = None
    main_hwnd = None
    for _ in range(25):
        time.sleep(2)
        for w in Desktop(backend="win32").windows():
            try:
                t = w.window_text()
                cn = w.class_name()
                if "EndNote" in t and w.is_visible() and cn.startswith("Afx:"):
                    pid = w.process_id()
                    main_hwnd = w.handle
                    break
            except Exception:
                pass
        if pid and main_hwnd:
            break

    if not pid or not main_hwnd:
        print("[ERROR] Timed out waiting for EndNote main window.", file=sys.stderr)
        return 1

    time.sleep(4)

    def dismiss_modals() -> None:
        for w in Desktop(backend="win32").windows(process=pid):
            if w.is_visible() and w.handle != main_hwnd and w.class_name() == "#32770":
                print(f"Dismissing startup modal: {w.window_text()!r}", flush=True)
                u32.PostMessageW(w.handle, WM_CLOSE, 0, 0)
                time.sleep(2)
        for w in Desktop(backend="win32").windows(process=pid):
            if w.is_visible() and w.handle != main_hwnd and "Update" in w.window_text():
                u_upd = UIAWrapper(UIAElementInfo(w.handle))
                for b in u_upd.descendants(control_type="Button"):
                    if any(k in b.window_text() for k in ("Cancel", "Remind", "Ignore", "Close", "Skip")):
                        b.invoke()
                        time.sleep(2)
                        break

    def refresh_main_hwnd() -> int:
        for w in Desktop(backend="win32").windows(process=pid):
            if w.is_visible() and w.class_name().startswith("Afx:"):
                return w.handle
        return main_hwnd

    def list_menu_items():
        out = []
        for w in Desktop(backend="win32").windows(process=pid):
            if w.is_visible() and not w.class_name().startswith("UAC"):
                try:
                    uw = UIAWrapper(UIAElementInfo(w.handle))
                    for c in uw.descendants(control_type="MenuItem"):
                        r = c.rectangle()
                        if r.width() > 0:
                            out.append((c.window_text(), r.left, r.top, c))
                except Exception:
                    pass
        return out

    def close_popups() -> None:
        for w in Desktop(backend="win32").windows(process=pid):
            if w.is_visible() and w.handle != main_hwnd and not w.class_name().startswith("UAC"):
                u32.PostMessageW(w.handle, WM_CLOSE, 0, 0)
        time.sleep(1.5)

    try:
        dismiss_modals()
        u32.ShowWindow(main_hwnd, SW_MAXIMIZE)
        time.sleep(1.5)

        # Step 1: Create isolated .enl library
        u_main = UIAWrapper(UIAElementInfo(main_hwnd))
        create_btns = [c for c in u_main.descendants(control_type="Button") if c.window_text() == "Create a new library"]
        if create_btns:
            threading.Thread(target=create_btns[0].invoke, daemon=True).start()
            time.sleep(3)
        else:
            file_items = [c for t, l, top, c in list_menu_items() if t == "File"]
            if not file_items:
                raise RuntimeError("Could not locate File menu to create a new library.")
            threading.Thread(target=file_items[0].invoke, daemon=True).start()
            time.sleep(2)
            new_items = [c for t, l, top, c in list_menu_items() if t == "New..."]
            if not new_items:
                raise RuntimeError("Could not locate File -> New... menu item.")
            threading.Thread(target=new_items[0].invoke, daemon=True).start()
            time.sleep(3)

        save_dlg = None
        for _ in range(10):
            for w in Desktop(backend="win32").windows(process=pid):
                if w.is_visible() and w.handle != main_hwnd and w.class_name() == "#32770":
                    save_dlg = w
                    break
            if save_dlg:
                break
            time.sleep(1)
        if not save_dlg:
            raise RuntimeError("New Reference Library dialog did not appear.")

        u_dlg = UIAWrapper(UIAElementInfo(save_dlg.handle))
        edit_box = [c for c in u_dlg.descendants(control_type="Edit") if c.automation_id() == AID_SAVE_FILENAME_EDIT][0]
        edit_box.set_edit_text(enl_abs)
        save_btn = [c for c in u_dlg.descendants(control_type="Button") if c.automation_id() == AID_SAVE_BUTTON][0]
        save_btn.invoke()
        time.sleep(5)
        if not os.path.exists(enl_abs):
            raise RuntimeError(f"Failed to create library file: {enl_abs}")
        main_hwnd = refresh_main_hwnd()
        close_popups()
        print(f"Created isolated library: {enl_abs}", flush=True)

        app_w32 = Application(backend="win32").connect(process=pid)

        # Step 2: Import each .ris file via File -> Import -> File...
        for ris in ris_paths:
            ris_abs = os.path.abspath(ris)
            file_it = [c for t, l, top, c in list_menu_items() if t == "File"][0]
            threading.Thread(target=file_it.invoke, daemon=True).start()
            time.sleep(2.5)
            imp_it = [c for t, l, top, c in list_menu_items() if t == "Import"][0]
            threading.Thread(target=imp_it.invoke, daemon=True).start()
            time.sleep(2.5)
            file_sub = [c for t, l, top, c in list_menu_items() if t == "File..."][0]
            threading.Thread(target=file_sub.invoke, daemon=True).start()
            time.sleep(3)

            imp_dlg = app_w32.window(title="Import File", class_name="#32770")
            imp_dlg.wait("exists", timeout=10)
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
            time.sleep(3)

            open_dlg = None
            for _ in range(10):
                for w in Desktop(backend="win32").windows(process=pid):
                    if w.is_visible() and w.class_name() == "#32770" and w.handle != imp_dlg.handle:
                        open_dlg = w
                        break
                if open_dlg:
                    break
                time.sleep(1)
            if not open_dlg:
                raise RuntimeError("Choose File dialog did not appear.")

            open_w = app_w32.window(handle=open_dlg.handle)
            fe = open_w.child_window(control_id=CID_OPEN_FILE_EDIT, class_name="Edit")
            fe.set_edit_text(ris_abs)
            u32.PostMessageW(open_dlg.handle, WM_COMMAND, 1, 0)
            time.sleep(3)

            import_btn = imp_dlg.child_window(control_id=CID_IMPORT_OK)
            u32.PostMessageW(imp_dlg.handle, WM_COMMAND, CID_IMPORT_OK, import_btn.handle)
            time.sleep(6)
            close_popups()
            print(f"Imported RIS: {ris_abs}", flush=True)

        # Step 3: Select all imported rows via cross-process LVM_SETITEMSTATE
        mw = app_w32.window(handle=main_hwnd)
        lv = None
        for c in mw.descendants():
            if c.class_name() == "SysListView32" and c.is_visible():
                cnt = u32.SendMessageW(c.handle, LVM_GETITEMCOUNT, 0, 0)
                if cnt > 0:
                    lv = c
                    break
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
        time.sleep(1.5)
        sel = u32.SendMessageW(lv.handle, LVM_GETSELECTEDCOUNT, 0, 0)
        print(f"Selected {sel}/{cnt} references", flush=True)

        # Step 4: References -> Find Full Text -> Find Full Text
        ref_it = [c for t, l, top, c in list_menu_items() if t == "References"][0]
        threading.Thread(target=ref_it.invoke, daemon=True).start()
        time.sleep(2.5)

        fft1 = sorted([(l, c) for t, l, top, c in list_menu_items() if t == "Find Full Text"], key=lambda x: x[0])
        if not fft1:
            raise RuntimeError("Could not find 'Find Full Text' under References menu.")
        threading.Thread(target=fft1[0][1].invoke, daemon=True).start()
        time.sleep(2.5)

        fft2 = sorted([(l, c) for t, l, top, c in list_menu_items() if t == "Find Full Text"], key=lambda x: x[0])
        threading.Thread(target=fft2[-1][1].invoke, daemon=True).start()
        time.sleep(4)
        close_popups()

        # Step 5: Poll TreeView until Searching... finishes
        tv = None
        for c in mw.descendants():
            if c.class_name() == "SysTreeView32" and c.is_visible():
                roots = [r.text() for r in c.roots()]
                if any("Find Full Text" in r for r in roots):
                    tv = c
                    break

        t0 = time.time()
        seen_fft = False
        final_kids: list[str] = []
        while time.time() - t0 < timeout_s:
            pdfs = glob.glob(os.path.join(data_dir, "PDF", "**", "*.pdf"), recursive=True)
            kids = []
            if tv is not None:
                try:
                    ffs = [r for r in tv.roots() if "Find Full Text" in r.text()]
                    if ffs:
                        kids = [c.text() for c in ffs[0].children()]
                except Exception as exc:
                    kids = [f"err:{exc}"]
            final_kids = kids
            print(f"t={round(time.time()-t0)}s status={kids} pdfs={len(pdfs)}", flush=True)
            if kids:
                seen_fft = True
            if seen_fft and kids and not any("Search" in k for k in kids):
                time.sleep(5)
                break
            time.sleep(15)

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
                print(f"  Copied -> {dst} ({os.path.getsize(dst)//1024} KB)", flush=True)
        else:
            for p in valid_pdfs:
                print(f"  PDF: {p} ({os.path.getsize(p)//1024} KB)", flush=True)

        return 0
    finally:
        if not keep_open and main_hwnd:
            u32.PostMessageW(main_hwnd, WM_CLOSE, 0, 0)
            time.sleep(4)


def main() -> int:
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8")
    parser = argparse.ArgumentParser(description="Automate EndNote 2025 RIS import and Find Full Text.")
    parser.add_argument("ris_files", nargs="+", help="One or more UTF-8 .ris files to import.")
    parser.add_argument("--library", required=True, help="Path for the isolated .enl library to create.")
    parser.add_argument("--out-dir", default=None, help="Optional directory to copy verified PDFs into.")
    parser.add_argument("--timeout", type=int, default=360, help="Max seconds to wait for Find Full Text (default: 360).")
    parser.add_argument("--overwrite", action="store_true", help="Remove existing --library .enl/.Data before creating.")
    parser.add_argument("--keep-open", action="store_true", help="Leave EndNote open when finished.")
    parser.add_argument("--dry-run", action="store_true", help="Only inspect RIS record count and DOI publisher breakdown.")
    args = parser.parse_args()

    for p in args.ris_files:
        if not os.path.isfile(p):
            print(f"[ERROR] RIS file not found: {p}", file=sys.stderr)
            return 1

    summary = inspect_ris_files(args.ris_files)
    print(f"RIS pre-check: {summary['records']} records, {summary['dois']} DOIs, publishers={summary['publishers']}", flush=True)
    if summary["publishers"].get("Elsevier", 0) > 0:
        print("[NOTE] Elsevier (10.1016/) DOIs typically return 'Found URL' rather than 'Found PDF' in EndNote Find Full Text.", flush=True)

    if args.dry_run:
        return 0

    return run_endnote_pipeline(
        ris_paths=args.ris_files,
        enl_path=args.library,
        out_dir=args.out_dir,
        timeout_s=args.timeout,
        overwrite=args.overwrite,
        keep_open=args.keep_open,
    )


if __name__ == "__main__":
    sys.exit(main())
