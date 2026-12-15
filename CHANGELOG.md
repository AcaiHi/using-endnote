# Changelog

本檔案記錄 `using-endnote` 從 2026-11-27 現場實戰封裝的 Python 初版，一路修復缺陷並重構為「零依賴 Go 核心 CLI（`endnote-ctl`）＋ 最小 Windows `pywinauto` UIA 橋接層」的完整演進與架構取捨。

---

## [Unreleased]

### Fixed
- **EndNote 2025 自動開啟資料庫視窗偵測與多視窗隔離（#13）**：`select_main_window_candidate()` 改以啟動行程 PID 優先鎖定可見 `Afx:` 主視窗（排除隱藏框架與 `com.endnote.async_tasks`），新建隔離 `.enl` 後透過 `select_new_library_hwnd()` 切換至新庫視窗（相容首次啟動同框改名與隱藏副檔名），並以 `should_scan_menu_window()` / `should_close_popup_window()` 隔離其他已開啟的個人資料庫視窗。
- **存檔對話框避開 Shell UIA 阻塞（#13）**：`New Reference Library`（`#32770`）改用 Win32 `control_id=1001`/`1` 與 `PostMessageW(WM_COMMAND)` 送出，避開 UIA 遍歷 Windows Shell `DirectUIHWND` 逾時；同時新增 `safe_windows()` 攔截視窗關閉競爭條件的 `InvalidWindowHandle`。
- **二級 `Find Full Text` 選單座標防重與狀態樹容錯（#13）**：`pick_submenu_item()` 要求子選單座標與父層拉開水平距離（`abs(left - parent_left) > 40`），避免重複枚舉父層 `Find Full Text` 導致誤點；`evaluate_fft_poll()` 修復狀態樹暫時讀取例外誤判完成的缺陷，並保留 30 秒無狀態早停與依安全優先序關閉確認框（`pick_dismiss_button_index()`）。

### Added
- **UIA 橋接純函式抽離與跨平台單元測試**：將視窗篩選、隔離庫比對、子選單座標挑選、確認框按鍵優先序與 TreeView 輪詢邏輯抽離為 `scripts/uia_bridge.py` 純函式（同步更新 `src/internal/bridge/assets/uia_bridge.py`），新增 `scripts/test_uia_bridge.py` 並接入 `.github/workflows/ci.yml` 雙平台 Python CI；同步更新 `reference/uia-gotchas.md`、雙語 `README` 與 `evals/eval-record.json`。

---

## [1.0.1] - 2026-12-14

### Added
- **單一執行檔 `//go:embed` 內嵌 UIA 橋接層（#9）**：將最小 Windows UIA 橋接腳本 `uia_bridge.py` 透過 `//go:embed` 內嵌進 `endnote-ctl`；當單一執行檔被放進任意 `PATH` 目錄且未指定 `--bridge` / `ENDNOTE_BRIDGE` 或旁側 `scripts/` 時，自動解壓至暫存目錄執行並於結束後清理。新增內嵌一致性、暫存解壓清理與覆寫優先序單元測試。

### Changed
- **接入共用衛生閘門（`AcaiHi/skill-ci`）**：於 `.github/workflows/ci.yml` 新增 `hygiene` job 執行 `AcaiHi/skill-ci/.github/workflows/skill-hygiene.yml@v1`（#9）。
- **跨平台可攜 `PATH` 命令契約**：改寫 `SKILL.md`、`README.md` 與 `README.en.md`，移除個人目錄與 `& $EXE` 探測樣板，統一直接透過 `PATH` 呼叫 `endnote-ctl` 並補齊安裝至 `PATH` 指南；負觸發邊界改以能力語意表述；測試檔改用 `t.TempDir()` 取代絕對磁碟路徑。

---

## [1.0.0] - 2026-12-11

透過四個獨立分類 Issue 與 PR（#1/#2、#3/#4、#5/#6、#7/#8）完成全面重構、測試覆蓋與開源化，並通過 Ubuntu + Windows 雙平台 CI 與 4 平台交叉編譯驗證。

### 為什麼從純 Python 重構為「Go 核心 + 最小 Python UIA 橋接」
- **消除腳本分裂與重複邏輯**：v0.1.0 由三支獨立 Python 腳本組成，`DEFAULT_ENDNOTE_PATHS`、`has_running_endnote()` 與 `is_valid_pdf()` 複製散落各處，已直接導致 `check_env.py` 與 `find_full_text.py` 路徑探測不一致的真實 Bug。集中為單一零依賴 Go 執行檔（`endnote-ctl`）後，一次根除分裂並獲得毫秒級啟動與強型別 JSON 輸出。
- **解鎖跨平台 Tier 0 能力**：書目預檢（`inspect-ris`）、BibTeX 轉標準 UTF-8 RIS（`bib2ris`）、PDF `%PDF-` 魔數驗證（`list-pdfs`）、未命中 DOI 差集報表（`diff`）與 `run --dry-run` 本質上不依賴 Windows；改以純 Go 實作後，macOS、Linux 與 CI 環境都能完整執行並受 `go test -race` 保護。
- **務實保留最小 `pywinauto` 橋接層（為何不硬寫 Go UIA）**：EndNote 2025 的選單與狀態樹屬於 MFC/Afx 自訂控制項，若在 Go 中直接透過 `go-ole` 呼叫 COM `IUIAutomation`，必須手寫大量 vtable 綁定與 32/64-bit `TVITEM` 結構對齊，維護成本高且脆弱。將 Windows GUI 互動收斂進單一精簡的 `scripts/uia_bridge.py` 並由 Go 統一調度與產出事後報表，是穩定性、效能與可維護性的最佳平衡點。

### Fixed (Issue #1 / PR #2, Issue #5 / PR #6)
- **修復 `--dry-run` 強制要求 `--library` 必敗 Bug**：不再因缺少 `--library` 直接以 exit code 2 中止；純預檢模式跨平台皆可 exit 0 完成。
- **統一 4 路徑 EndNote 探測**：`ENDNOTE_EXE` 環境變數優先，接著依序探測 EndNote 2025 / 21 的 `Program Files (x86)` 與 `Program Files` 共四組預設路徑。
- **以條件輪詢取代 `[0]` 硬索引與盲等**：`scripts/uia_bridge.py` 全面改用 `wait_until`、`wait_for_menu_item`、`wait_for_control`、`wait_for_dialog`，並加入啟動後英文介面偵測與 `finally` 確認框清理防殘留孤兒進程。
- **修復 PDF 頁數估算 off-by-one 缺陷**：於 PR #6 單元測試抓出 `InspectFile` 中 `/Type /Page\b` 已排除 `/Type /Pages` 卻多扣一次的問題並即時修正。

### Added (Issue #3 / PR #4, Issue #5 / PR #6, Issue #7 / PR #8)
- **零依賴 Go 1.24 核心 CLI（`src/` -> `endnote-ctl`）**：
  - `doctor` / `check-env`：分級檢驗 Tier 0（跨平台純 Go）與 Tier 1（Windows EndNote UIA）就緒狀態，支援 `--json`。
  - `inspect-ris`：處理 UTF-8 BOM、CRLF、多行續行、未閉合 `ER  -` 警告、12 家出版社 DOI 前綴分類與 Elsevier 命中率預警。
  - `bib2ris` / `from-bib`：內建純 Go BibTeX 轉 UTF-8 RIS 轉換器（支援多層大括號、機構作者 `{...}` 內保留 `and`、文獻類型映射、頁碼拆分與 DOI 正規化）。
  - `list-pdfs`：純 Go 唯讀掃描 `.enl` / `.Data/PDF`，核驗 5-byte `%PDF-` 魔數與 >= 1 KB 大小（主動識別偽裝成 PDF 的 HTML 阻擋頁）。
  - `diff` / `report`：交叉比對原始 `.ris` 條目與已下載合法 PDF（支援 DOI、正規化標題與第一作者+年份比對），產出命中率與含 `https://doi.org/<doi>` 的未命中待補抓清單。
  - `run` / `find-full-text`：統一執行入口，支援旗標放位置參數前後、`--dry-run` 跨平台預檢、`--json-report` 與 `-ldflags` 版本注入（`--version`）。
- **自動化測試與微基準測試**：整體語句覆蓋率 **82.4%**（`internal/ris` 92.9%、`internal/pdf` 85.7%、`internal/env` 80.2%、`main` 74.3%），`go test -race` 於 Ubuntu + Windows 全綠；內建 4 項真實 Go Benchmark（RIS 解析 83.58 MB/s、BibTeX 轉換 81.73 MB/s）。
- **CI/CD 與 4 平台發佈管線**：新增 `.github/workflows/ci.yml`（Ubuntu + Windows Go 測試、Python 橋接語法檢查、4 平台交叉編譯）與 `.github/workflows/release.yml`（推 tag 自動上架 Windows / macOS arm64 & amd64 / Linux 執行檔與 `checksums.txt`）。
- **雙語架構圖與完整開源文件**：以 `actflow v1.1.0 --theme clean --strict-uml`（0E/0W）繪製中英文雙版純向量架構圖（`docs/diagrams/architecture-{zh,en}.{yaml,svg,png}`），補齊對稱雙語 `README.md` + `README.en.md`、更新 `SKILL.md`、去敏 `evals/evals.json` 與 `evals/eval-record.json`。

### Changed & Removed
- 將舊版 4 支分散 Python 腳本（`check_env.py`、`find_full_text.py`、`list_pdfs.py`、`env_utils.py`）收斂為單一最小 Windows 橋接層 `scripts/uia_bridge.py`。

---

## [0.1.0] - 2026-11-27

首次封裝發佈：將論文文獻實戰中驗證成功的 EndNote 2025 背景自動化流程整理為可跨 session 複用的 Agent Skill。

### Added
- 建立初版 Python 腳本組（`scripts/check_env.py`、`scripts/find_full_text.py`、`scripts/list_pdfs.py`）：支援無參數啟動 EndNote 2025、自動關閉更新彈窗、建立獨立 `.enl` 資料庫、UTF-8 RIS 匯入、跨行程 `VirtualAllocEx` + `LVM_SETITEMSTATE` 背景全選與 `SysTreeView32` 輪詢。
- 撰寫 `SKILL.md`、`reference/uia-gotchas.md`（完整紀錄 EndNote 2025 `#32770` 控制項 ID 與 MFC 阻塞選單處理）與初版去敏 `evals/evals.json`。
- 確立出版社實測命中率邊界（SpringerLink 高命中 vs. Elsevier ScienceDirect `Found URL`）與嚴禁繞過 Cloudflare／驗證碼的合規紅線。
