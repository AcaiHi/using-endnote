from __future__ import annotations

import os
import sys
import tempfile
import unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import uia_bridge  # noqa: E402


class TestMainWindowDetection(unittest.TestCase):
    def test_auto_opened_library_frame_matches_pid_over_hidden_title(self) -> None:
        # Regression: EndNote 2025 auto-opens previous .enl library whose visible Afx: title
        # is "<library>.enl" while the "EndNote 2025" frame is hidden and async_tasks is separate.
        windows = [
            (1234, 100, "Afx:00400000:8", "EndNote 2025", False),
            (1234, 101, "Afx:00400000:8", "com.endnote.async_tasks", True),
            (1234, 102, "Afx:00400000:8", "PersonalRefs.enl", True),
        ]
        self.assertEqual(uia_bridge.select_main_window_candidate(windows, 1234), (1234, 102))

    def test_clean_first_launch_window_matches_pid(self) -> None:
        windows = [
            (2222, 200, "#32770", "EndNote 2025 Update", True),
            (2222, 201, "Afx:00400000:8", "EndNote 2025", True),
        ]
        self.assertEqual(uia_bridge.select_main_window_candidate(windows, 2222), (2222, 201))

    def test_fallback_when_launcher_pid_delegates(self) -> None:
        windows = [
            (9999, 300, "Afx:00400000:8", "com.endnote.async_tasks", True),
            (9999, 301, "Afx:00400000:8", "Research.enl", True),
        ]
        self.assertEqual(uia_bridge.select_main_window_candidate(windows, 1111), (9999, 301))

    def test_empty_and_non_afx_windows_ignored(self) -> None:
        windows = [
            (1234, 400, "#32770", "EndNote Warning", True),
            (1234, 401, "Afx:00400000:8", "   ", True),
        ]
        self.assertIsNone(uia_bridge.select_main_window_candidate(windows, 1234))


class TestNewLibraryAndWindowIsolation(unittest.TestCase):
    def test_switches_to_isolated_library_when_prior_library_open(self) -> None:
        windows = [
            (102, "Afx:00400000:8", "test_batch.enl", True),
            (103, "Afx:00400000:8", "batch.enl", True),
        ]
        got = uia_bridge.select_new_library_hwnd(windows, "/tmp/batch.enl", 102, "test_batch.enl")
        self.assertEqual(got, 103)

    def test_clean_first_launch_inplace_title_without_extension(self) -> None:
        # Windows Explorer "Hide extensions for known file types" can expose stem only.
        windows = [(201, "Afx:00400000:8", "EndNote 2025 - [batch]", True)]
        got = uia_bridge.select_new_library_hwnd(windows, "C:/work/batch.enl", 201, "EndNote 2025")
        self.assertEqual(got, 201)

    def test_prevents_substring_false_match_on_same_window(self) -> None:
        windows = [(102, "Afx:00400000:8", "test_batch.enl", True)]
        self.assertIsNone(uia_bridge.select_new_library_hwnd(windows, "/tmp/batch.enl", 102, "test_batch.enl"))
        self.assertIsNone(uia_bridge.select_new_library_hwnd(windows, "/tmp/batch.enl", 999, "EndNote 2025"))

    def test_unicode_cjk_boundaries_and_safe_fallback(self) -> None:
        cjk_other = [(102, "Afx:00400000:8", "參考論文.enl", True)]
        self.assertIsNone(uia_bridge.select_new_library_hwnd(cjk_other, "/tmp/論文.enl", 999, "EndNote 2025"))

        cjk_exact = [(104, "Afx:00400000:8", "EndNote 2025 - [論文]", True)]
        self.assertEqual(uia_bridge.select_new_library_hwnd(cjk_exact, "/tmp/論文.enl", 104, "EndNote 2025"), 104)

        # Refuses fallback onto a pre-opened .enl window when new window cannot be matched
        preopened = [(102, "Afx:00400000:8", "PersonalRefs.enl", True)]
        self.assertIsNone(uia_bridge.resolve_new_library_hwnd(preopened, "/tmp/batch.enl", 102, "PersonalRefs.enl"))

        # Single non-.enl window (clean first launch with opaque title) allows safe fallback
        clean_single = [(201, "Afx:00400000:8", "EndNote 2025", True)]
        self.assertEqual(uia_bridge.resolve_new_library_hwnd(clean_single, "/tmp/batch.enl", 201, "EndNote 2025"), 201)

    def test_menu_scan_and_popup_close_preserve_other_libraries(self) -> None:
        # main_hwnd (103), pre-opened library (102), popup menu (500), UAC/async/dialog
        self.assertTrue(uia_bridge.should_scan_menu_window(103, 103, "Afx:Frame", "batch.enl", True))
        self.assertTrue(uia_bridge.should_scan_menu_window(500, 103, "Afx:Popup", "", True))
        self.assertFalse(uia_bridge.should_scan_menu_window(102, 103, "Afx:Frame", "Personal.enl", True))
        self.assertFalse(uia_bridge.should_scan_menu_window(501, 103, "UACWindow", "", True))

        self.assertFalse(uia_bridge.should_close_popup_window(103, 103, "Afx:Frame", "batch.enl", True))
        self.assertFalse(uia_bridge.should_close_popup_window(102, 103, "Afx:Frame", "Personal.enl", True))
        self.assertTrue(uia_bridge.should_close_popup_window(500, 103, "Afx:Popup", "", True))
        self.assertTrue(uia_bridge.should_close_popup_window(502, 103, "#32768", "", True))


class TestSubmenuAndPolling(unittest.TestCase):
    def test_pick_submenu_rejects_duplicate_parent_coordinates(self) -> None:
        # Regression: UIA returns parent "Find Full Text" twice at left=85 (frame + popup).
        items = [
            ("Find Full Text", 85, 190, "parent_frame"),
            ("Find Full Text", 85, 190, "parent_popup"),
        ]
        self.assertIsNone(uia_bridge.pick_submenu_item(items, "Find Full Text", parent_left=85))

        items.append(("Find Full Text", 460, 190, "submenu_cmd"))
        self.assertEqual(uia_bridge.pick_submenu_item(items, "Find Full Text", parent_left=85), "submenu_cmd")

    def test_pick_submenu_supports_left_flipped_submenu(self) -> None:
        items = [
            ("Find Full Text", 1600, 190, "parent_popup"),
            ("Find Full Text", 1280, 190, "submenu_left"),
        ]
        self.assertEqual(uia_bridge.pick_submenu_item(items, "Find Full Text", parent_left=1600), "submenu_left")

    def test_evaluate_fft_poll_lifecycle_and_transient_error(self) -> None:
        # Initially empty, wait under 30s
        self.assertEqual(uia_bridge.evaluate_fft_poll(False, [], 5.0), (False, False, ""))
        # Active search observed
        self.assertEqual(
            uia_bridge.evaluate_fft_poll(False, ["Searching... (10)"], 6.0),
            (False, True, ""),
        )
        # Transient COM/UIA read error mid-search must NOT finish prematurely
        self.assertEqual(
            uia_bridge.evaluate_fft_poll(True, ["err:COMError"], 12.0, poll_error=True),
            (False, True, ""),
        )
        # Final status buckets observed
        self.assertEqual(
            uia_bridge.evaluate_fft_poll(True, ["Found PDF (4)", "Not found (6)"], 42.0),
            (True, True, "completed"),
        )
        # No status within 30s triggers early abort
        self.assertEqual(
            uia_bridge.evaluate_fft_poll(False, [], 30.1),
            (True, False, "no_status_timeout"),
        )

    def test_dismiss_button_priority_avoids_cancel_over_ok_or_no(self) -> None:
        self.assertEqual(uia_bridge.pick_dismiss_button_index(["Cancel", "OK"]), 1)
        self.assertEqual(uia_bridge.pick_dismiss_button_index(["Yes", "No", "Cancel"]), 1)
        self.assertEqual(uia_bridge.pick_dismiss_button_index(["Save", "Don't Save", "Cancel"]), 1)
        self.assertIsNone(uia_bridge.pick_dismiss_button_index(["Retry"]))


class TestPDFValidation(unittest.TestCase):
    def test_is_valid_pdf_checks_magic_header_and_min_size(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            good = os.path.join(tmp, "good.pdf")
            with open(good, "wb") as fh:
                fh.write(b"%PDF-1.7\n" + b"0" * 1024)
            self.assertTrue(uia_bridge.is_valid_pdf(good))

            html_stub = os.path.join(tmp, "blocked.pdf")
            with open(html_stub, "wb") as fh:
                fh.write(b"<!DOCTYPE html><html>Blocked</html>" + b" " * 1024)
            self.assertFalse(uia_bridge.is_valid_pdf(html_stub))

            tiny = os.path.join(tmp, "tiny.pdf")
            with open(tiny, "wb") as fh:
                fh.write(b"%PDF-1.7\n")
            self.assertFalse(uia_bridge.is_valid_pdf(tiny))
            self.assertFalse(uia_bridge.is_valid_pdf(os.path.join(tmp, "missing.pdf")))


if __name__ == "__main__":
    unittest.main()
