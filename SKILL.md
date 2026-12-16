---
name: using-endnote
description: 以原生零依賴 Go CLI（endnote-ctl）搭配內嵌 Windows 最小 pywinauto/Win32 UIA 橋接層，非侵入式操控本機 EndNote 2025：支援跨平台 RIS 語法與出版社分布預檢、BibTeX 轉 UTF-8 RIS、唯讀掃描既有 .enl／.Data\PDF 並核驗 %PDF- 檔頭、產出未命中 DOI 補抓清單，以及在 Windows 上建立獨立 .enl、背景全選並執行 Find Full Text 下載全文 PDF。當使用者說「用 EndNote 下載全文」「透過 EndNote 抓 PDF」「匯入 RIS 到 EndNote」「把 bib 轉成 RIS 丟 EndNote」「跑 Find Full Text」「檢查 EndNote 環境」「看 EndNote 抓了哪些 PDF」「核對哪些 DOI 沒抓到」「Find Full Text 只出現 Found URL／Not found／0 PDF」，或提供 .ris／.bib／.enl 檔要批次取得學術全文與診斷 Elsevier／Springer 命中率差異時使用。僅自動化 EndNote 內建合法 Find Full Text，絕不繞過 Cloudflare 或驗證碼；不負責跨來源學術文獻檢索綜述，也不負責碩士論文全文排版與 Word 編譯。
---

# Using EndNote（`endnote-ctl`）

本技能以**零外部依賴的原生 Go 核心執行檔（`endnote-ctl`）**統一處理環境檢查、RIS 語法與出版社分布預檢、BibTeX 轉 RIS、PDF `%PDF-` 魔數驗證與未命中 DOI 交叉比對（Tier 0，Windows / macOS / Linux 全跨平台），僅在 Windows 實際操控 EndNote 2025 桌面介面時調用最小 `scripts/uia_bridge.py`（Tier 1）。直接呼叫執行檔即可，無須閱讀原始碼。

## 執行前提

以下指令假設 `endnote-ctl` 已安裝於 `PATH`；未安裝請見 [README.md](README.md)（單一執行檔已內嵌最小 UIA 橋接腳本，放置於任意 `PATH` 目錄即可獨立運作；在 WSL 中執行非 `--dry-run` 實際抓取時需呼叫 Windows 宿主端 `endnote-ctl.exe` 與宿主 `python.exe`）。

## 工作流程

複製此清單並逐項完成：

```text
- [ ] 1. 檢查環境（endnote-ctl doctor：確認 EndNote 2025/21、Python/pywinauto 與無衝突進程）
- [ ] 2. 若輸入為 .bib，先轉為 UTF-8 .ris（endnote-ctl bib2ris）
- [ ] 3. 預檢 .ris 語法與 DOI 出版社分布（endnote-ctl inspect-ris 或 run --dry-run）
- [ ] 4. 執行批次抓取（endnote-ctl run：建獨立 .enl、匯入 .ris、背景全選並跑 Find Full Text）
- [ ] 5. 驗證 PDF 並交付未命中 DOI 清單（endnote-ctl list-pdfs 與 diff）
```

1. **檢查環境**：執行 `endnote-ctl doctor`（或 `--json`）。確認 Tier 0 與 Tier 1 狀態；若提示 `EndNote.exe` 正在執行，請先請使用者關閉正在開啟中的 EndNote（避免干擾使用者的個人資料庫）。
2. **BibTeX 轉 RIS（選用）**：若使用者提供 `.bib`，直接執行 `endnote-ctl bib2ris refs.bib -o refs.ris` 產出標準 UTF-8 RIS（自動保留 `{機構作者}` 內的 `and` 並正規化 DOI），無須臨時寫 Python 腳本。
3. **預檢 `.ris`**：執行 `endnote-ctl inspect-ris refs.ris` 或 `endnote-ctl run refs.ris --dry-run`（無須傳 `--library`，跨平台皆可用）。若清單幾乎全為 Elsevier (`10.1016/`)，先提醒使用者 EndNote 對 ScienceDirect 多半只回傳 `Found URL` 而非 `Found PDF`（見下方「出版社命中率邊界」），確認是否仍要啟動 EndNote 或改由使用者於瀏覽器下載。
4. **執行批次抓取（Windows）**：
   ```powershell
   endnote-ctl run refs.ris --library ".\endnote\batch.enl" --out-dir ".\fulltext" --json-report ".\endnote\report.json"
   ```
   - 底層使用內嵌的最小 UIA 橋接腳本（亦可透過 `--bridge` 或 `ENDNOTE_BRIDGE` 覆寫），全程走 UIA `invoke()` 與 Win32 `SendMessageW` / `LVM_SETITEMSTATE` 跨行程背景全選，**不搶前景滑鼠鍵盤、不修改使用者既有 `.enl` 也不動登錄檔**；完成後自動安全關閉 EndNote（含確認對話框處理）。
   - **英文介面防呆**：目前 UIA 橋接僅支援**英文介面 EndNote 2025**；啟動後會主動檢查 `File` / `References` 選單或 `Create a new library` 按鈕，若偵測到非英文介面會立即回報明確錯誤並安全退出，避免卡死或 `IndexError`。
   - **千萬不要**直接把 `.enl` 路徑當作 `EndNote.exe` 命令列參數傳入（中文路徑或既有鎖定會導致啟動卡住）；橋接腳本一律無參數啟動後再由介面建立隔離資料庫。
5. **檢驗與交付**：`endnote-ctl run` 完成後會自動跑 `diff` 報表；也可隨時獨立執行 `endnote-ctl list-pdfs ".\endnote\batch.enl"` 與 `endnote-ctl diff refs.ris --pdfs ".\endnote\batch.enl"`，核驗每份 PDF 檔頭合法（`%PDF-` 且 >= 1 KB，排除 HTML 阻擋頁），回報成功清單、命中率與未命中條目的 `https://doi.org/<doi>` 直接補抓連結。

## 指令與 JSON 欄位速查

所有子命令皆支援將旗標放在位置參數之前或之後。

```text
endnote-ctl doctor [--json] [--bridge <path>]
endnote-ctl inspect-ris <a.ris> [b.ris ...] [--json] [--records]
endnote-ctl bib2ris <in.bib> [-o <out.ris>]
endnote-ctl list-pdfs <enl_or_pdf_dir> [--json]
endnote-ctl diff <a.ris> [b.ris ...] --pdfs <enl_or_pdf_dir> [--json] [--out <report.json>]
endnote-ctl run <a.ris> [b.ris ...] [--library <out.enl>] [--out-dir <dir>] [--timeout 360] [--overwrite] [--keep-open] [--dry-run] [--json-report <path>]
endnote-ctl --version
```

- `doctor --json` 鍵名：`os`, `arch`, `tier0_ready`, `tier1_ready`, `endnote_exe`, `endnote_source`, `python_path`, `python_version`, `pywinauto_ready`, `pymupdf_ready`, `bridge_script`, `running_endnote_pids`, `notes`（空值欄位自動省略）。
- `inspect-ris --json` 鍵名：`files`, `total_records`, `with_doi`, `missing_doi`, `publishers`, `warnings`, `elsevier_caveat`。
- `list-pdfs --json` 鍵名：`root`, `total_files`, `valid_count`, `invalid_count`, `publishers`, `files`（元素含 `path`, `name`, `size_bytes`, `size_kb`, `valid_pdf`, `reason`, `pages`, `publisher`）。
- `diff --json` 鍵名：`total_records`, `total_valid_pdfs`, `matched_count`, `missing_count`, `hit_rate_percent`, `publisher_breakdown`, `matched`（元素含 `title`, `first_author`, `year`, `doi`, `publisher`, `pdf_path`, `pdf_name`, `match_method`）, `missing`（元素含 `title`, `doi`, `doi_url`, `publisher`, `reason`）, `unmatched_pdfs`。

## 出版社命中率邊界與合規紅線

在校園／學術機構合法授權網路下執行 EndNote 2025 內建 `Find Full Text` 之實測表現如下：

| 出版社／DOI 前綴 | EndNote Find Full Text 實測表現 | 建議作法 |
| :--- | :--- | :--- |
| SpringerLink (`10.1007/`) | 高命中，通常直接 `Found PDF` 落盤 | 優先交給 `endnote-ctl run` 批次抓取 |
| Elsevier ScienceDirect (`10.1016/`) | 多數僅回傳 `Found URL` 或 `Not found`（0 PDF） | 先查合法 OA／機構典藏，餘者依 `diff` 產出的 `doi.org` 連結由使用者在瀏覽器下載 |
| ACM / Taylor & Francis / IEEE | 視校網直連與 OpenURL 設定而定，命中不穩定 | 可併入批次嘗試，未命中條目由 `diff` 整理後交回使用者瀏覽器 |

- **合規紅線**：本技能只自動化 EndNote 2025 內建的合法 `Find Full Text` 功能，**嚴禁**撰寫任何腳本繞過 Cloudflare、驗證碼（CAPTCHA）、反機器人挑戰或付費牆。
- **能力邊界**：不涵蓋跨來源學術文獻檢索與主題綜述，亦不涵蓋碩士論文 Markdown 編譯、APA6/IEEE 書目排版與 Word `.doc` 輸出。

## 維護

僅在 EndNote 改版導致對話框或選單控制項 ID 異動、需要維護 `scripts/uia_bridge.py` 時，才閱讀 [reference/uia-gotchas.md](reference/uia-gotchas.md)。
