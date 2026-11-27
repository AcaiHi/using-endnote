---
name: using-endnote
description: 在 Windows 上以 pywinauto 與 Win32 訊息非侵入式操控本機 EndNote 2025，建立獨立 .enl 資料庫、批次匯入 .ris（Reference Manager (RIS) + Unicode UTF-8）、背景全選並執行 Find Full Text 下載全文 PDF，並可唯讀掃描既有 .enl／.Data\PDF 內容、排查各出版社下載命中率問題與檢查環境。當使用者說「用 EndNote 下載全文」「透過 EndNote 抓 PDF」「匯入 RIS 到 EndNote」「跑 Find Full Text」「檢查 EndNote 環境」「看 EndNote 抓了哪些 PDF」「Find Full Text 只出現 Found URL／Not found／0 PDF」，或提供 .ris／.enl 檔要批次取得學術全文與診斷 Elsevier／Springer 命中率差異時使用。僅自動化 EndNote 內建合法 Find Full Text，不繞過 Cloudflare 或驗證碼；文獻檢索用 deep-research，論文排版與引用用 writing-thesis。
---

# Using EndNote

路徑：`$SKILL` = 本檔所在目錄。依賴：Windows 宿主、`EndNote 2025`（預設位於 `C:\Program Files (x86)\EndNote 2025\EndNote.exe`）、Python 3.8 以上、`pywinauto`（`pip install --user pywinauto`）；唯讀掃描 PDF 時選用 `pymupdf`（提取標題與出版社）。

- **Windows 原生環境（PowerShell / CMD / Git Bash）**：直接執行 `python "$SKILL/scripts/..."`。在 Git Bash 中執行請加上 `PYTHONIOENCODING=utf-8`。
- **WSL (Linux) 環境**：因為需要 Windows UIA 與 Win32 訊息操控桌面應用程式，**必須使用 Windows 宿主的 `python.exe`**，且 `.ris` 與 `.enl` 路徑需位於 Windows 磁碟。

## 工作流程

複製此清單並逐項完成：

```text
- [ ] 1. 檢查環境（確認 EndNote 2025、pywinauto 與目前無衝突進程）
- [ ] 2. 預檢 .ris 檔之 DOI 出版社分布（評估 Find Full Text 預期命中率）
- [ ] 3. 執行 find_full_text.py（建獨立 .enl、匯入 .ris、跑 Find Full Text）
- [ ] 4. 檢驗下載結果（list_pdfs.py）並回報成功清單與未命中原因
```

1. **檢查環境**：執行 `python "$SKILL/scripts/check_env.py"`。若回傳非 0，依提示補裝 `pywinauto` 或請使用者先關閉正在開啟中的 EndNote（避免干擾使用者的既有資料庫）。
2. **預檢 `.ris`**：執行 `find_full_text.py --dry-run <file.ris>` 檢視條目數、UTF-8 編碼與 DOI 出版社分布。若清單幾乎全為 Elsevier (`10.1016/`)，先提醒使用者 EndNote 對 ScienceDirect 多半只回傳 `Found URL` 而非 `Found PDF`（見下方「出版社命中率邊界」），確認是否仍要執行或直接改由使用者在瀏覽器下載。
3. **執行批次抓取**：
   ```bash
   python "$SKILL/scripts/find_full_text.py" refs.ris --library "D:\work\endnote\batch.enl" --out-dir "D:\work\fulltext"
   ```
   - 腳本全程走 UIA `invoke()` 與 Win32 `SendMessageW`／`LVM_SETITEMSTATE`，**不搶滑鼠鍵盤、不修改使用者既有 `.enl` 也不動登錄檔**；過程中桌面上會出現 EndNote 視窗，完成後自動關閉。
   - **千萬不要**直接把 `.enl` 路徑當作 `EndNote.exe` 命令列參數傳入（中文路徑或既有鎖定會導致啟動卡住）；腳本一律無參數啟動後再透過介面建立或開啟資料庫。
4. **檢驗與交付**：以 `python "$SKILL/scripts/list_pdfs.py" "D:\work\endnote\batch.enl"`（或指定 `--out-dir` 目錄）確認每份 PDF 檔頭合法（`%PDF-`）並列出大小與出版社統計，回報成功下載之全文路徑，並對未命中條目一併說明出版社限制（如 Elsevier `Found URL`）。

## 腳本（直接執行，不用讀）

```text
python "$SKILL/scripts/check_env.py"
python "$SKILL/scripts/find_full_text.py" <a.ris> [b.ris ...] --library <out.enl> [--out-dir <dir>] [--timeout 360] [--overwrite] [--keep-open] [--dry-run]
python "$SKILL/scripts/list_pdfs.py" <path_to_enl_or_pdf_dir> [--json]
```

- `check_env.py`：檢查作業系統、`EndNote.exe` 路徑、`pywinauto` 與執行中 EndNote 進程，不啟動 EndNote。
- `find_full_text.py`：建立獨立 `.enl` 資料庫、逐一匯入 `.ris`（`Reference Manager (RIS)` + `Unicode (UTF-8)`）、以 `LVM_SETITEMSTATE` 全選列表、觸發 `References -> Find Full Text -> Find Full Text` 並輪詢 `SysTreeView32` 直到 `Searching...` 結束，驗證並可複製 PDF 至 `--out-dir`。若目標 `.enl` 已存在，須明確加 `--overwrite` 才會清空重建。
- `list_pdfs.py`：唯讀掃描 `.enl` 對應之 `.Data\PDF\**\*.pdf`（不啟動 EndNote），檢查 `%PDF-` 檔頭、檔案大小，並於有安裝 `pymupdf` 時辨識出版社與首頁摘要。

## 出版社命中率邊界（實測結論）

在校園／學術網路下執行 EndNote 2025 內建 `Find Full Text` 之實測行為如下：

| 出版社／DOI 前綴 | EndNote Find Full Text 實測表現 | 建議作法 |
| :--- | :--- | :--- |
| SpringerLink (`10.1007/`) | 高命中，通常直接 `Found PDF` 落盤 | 優先交給 `find_full_text.py` 批次抓 |
| Elsevier ScienceDirect (`10.1016/`) | 多數僅回傳 `Found URL` 或 `Not found`（0 PDF） | 先查合法 OA／機構典藏，餘者請使用者於瀏覽器手動下載 |
| ACM / Taylor & Francis / IEEE | 視校網直連與 OpenURL 設定而定，命中不穩定 | 可併入批次嘗試，未命中則交回使用者瀏覽器 |

本技能只操作 EndNote 2025 內建的合法 `Find Full Text` 功能，**嚴禁**撰寫腳本繞過 Cloudflare、驗證碼或付費牆。

## 維護

僅在 EndNote 改版導致對話框或選單控制項失效、需要修改腳本時，才閱讀 [reference/uia-gotchas.md](reference/uia-gotchas.md)。
