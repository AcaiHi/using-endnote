# EndNote 2025 UIA / Win32 Automation Notes

Only read this reference when maintaining or debugging `scripts/uia_bridge.py` after an EndNote version upgrade.

## Contents

1. Startup Quirks
2. Menu & Popup Handling
3. Dialog Control IDs
4. Background ListView Selection
5. TreeView Polling & Status Buckets

## 1. Startup Quirks

- **Never pass `.enl` path on CLI**: Launching `EndNote.exe <path.enl>` hangs silently when `<path.enl>` contains non-ASCII/CJK directories or when a startup modal intercepts window creation. Always launch `EndNote.exe` with zero arguments, dismiss modals, then use `Create a new library` or `File -> New...`.
- **Update modal (`#32770`) & auto-opened library title**: EndNote 2025 frequently displays `EndNote 2025.4.x Update` (`class_name == "#32770"`) on startup, and when it auto-opens the last used library, the visible main `Afx:` window title is `<library>.enl` rather than containing `"EndNote"`. Detect the main window by `process_id == proc.pid`, `is_visible()`, `class_name.startswith("Afx:")`, and non-empty title (excluding `com.endnote.async_tasks`), close `#32770` modals via `WM_CLOSE` (`0x0010`), and after `File -> New...` (or `Create a new library` on a clean first launch) switch `main_hwnd` specifically to the newly created `<library>.enl` (or stem when extensions are hidden) so pre-existing open libraries are never scanned or touched.
- **Registry hygiene**: Do not clear or edit `HKCU\Software\ISI ResearchSoft\EndNote\Recent Libraries`. Creating a fresh library via `File -> New...` works cleanly even if EndNote opens a previous library on startup.

## 2. Menu & Popup Handling

- EndNote's top-level menus (`File`, `References`) are custom MFC/Afx menus whose `UIAWrapper.invoke()` blocks the calling Python thread while the popup menu stays open. Always wrap `MenuItem.invoke()` in `threading.Thread(..., daemon=True)` and sleep 2–2.5 s before querying popup items.
- Maximize the main window (`ShowWindow(main_hwnd, 3)`) before invoking menus so menu items have non-zero bounding rectangles (`r.width() > 0`).
- For two-level menus with identical labels (`References -> Find Full Text -> Find Full Text`), note that UIA enumerates the first-level item twice (once under the main frame and once under the popup window at the same `left` coordinate). Always record `parent_left` of the first-level item and wait for a visible `"Find Full Text"` `MenuItem` horizontally offset from the parent (`abs(left - parent_left) > 40`, preferring `left > parent_left + 40`) before invoking the submenu command.
- Always close stray popup windows (`WM_CLOSE = 0x0010`) after a dialog finishes without touching other visible `.enl` library windows; EndNote occasionally leaves parent menu popups visible.

## 3. Dialog Control IDs (EndNote 2025)

| Dialog | Window class | Control | ID / Automation ID | Notes |
| :--- | :--- | :--- | :--- | :--- |
| New Reference Library | `#32770` | File name Edit | `control_id=1001` | Set full normalized `.enl` path via Win32 `set_edit_text()` (avoid UIA `descendants()`, which can hang on Shell `DirectUIHWND`) |
| New Reference Library | `#32770` | Save Button | `control_id=1` | Trigger via `PostMessageW(hwnd, WM_COMMAND, 1, btn_hwnd)` |
| Import File | `#32770` | Choose... Button | `control_id=1097` | Trigger via `PostMessageW(hwnd, WM_COMMAND, 1097, btn_hwnd)` |
| Import File | `#32770` | Import Option ComboBox | `control_id=1124` | Select item containing `"Reference Manager (RIS)"` |
| Import File | `#32770` | Duplicates ComboBox | `control_id=1125` | Default (Import All) |
| Import File | `#32770` | Text Translation ComboBox | `control_id=1127` | Select item containing `"UTF-8"` (`Unicode (UTF-8)`) |
| Import File | `#32770` | Import Button | `control_id=1` | Trigger via `PostMessageW(hwnd, WM_COMMAND, 1, btn_hwnd)` |
| Open File (`開啟` / `Open`) | `#32770` | File name Edit | `control_id=1148` | Set full `.ris` path, confirm via `PostMessageW(hwnd, WM_COMMAND, 1, 0)` |

## 4. Background ListView Selection

- Do not use `Ctrl+A` / `send_keys`: it steals foreground focus and fails when the user switches windows.
- Instead, allocate an `LVITEM` struct inside the EndNote process via `OpenProcess` + `VirtualAllocEx` + `WriteProcessMemory`, then send `LVM_SETITEMSTATE` (`0x102B`) with `wParam = -1` (all items) and `state = stateMask = LVIS_SELECTED (2)`.
- Verify selection with `LVM_GETSELECTEDCOUNT` (`0x1032`). Note that 64-bit Python automating 32-bit EndNote triggers a `pywinauto` `UserWarning`, which is harmless because `LVITEM` layout (`<IiiII`) only uses 32-bit fields up to `stateMask`.

## 5. TreeView Polling & Status Buckets

- Locate the left navigation `SysTreeView32` whose roots include `"Find Full Text"`.
- While running, children under `"Find Full Text"` include `"Searching..."`. Completion is reached when children exist and none contain `"Search"` (typical final buckets: `"Found PDF"`, `"Found URL"`, `"Not found"`). Ignore transient UIA read exceptions during polling so an active search does not abort prematurely, and abort early if no `"Find Full Text"` status appears within 30 s.
- PDFs are written under `<library>.Data\PDF\<10-digit-hash>\*.pdf`. Always verify the first 5 bytes equal `b"%PDF-"` and size >= 1 KB before accepting a file.
