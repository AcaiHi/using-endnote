# using-endnote：不搶焦點、不動資料庫的 EndNote 2025 全文自動化工具

[![CI](https://github.com/AcaiHi/using-endnote/actions/workflows/ci.yml/badge.svg)](https://github.com/AcaiHi/using-endnote/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/AcaiHi/using-endnote)](https://github.com/AcaiHi/using-endnote/releases)
[![Go](https://img.shields.io/badge/Go-1.24-00ADD8?logo=go&logoColor=white)](src/go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)

**繁體中文** | [English](README.en.md)

寫論文找文獻時，手上常常有一份 `.bib` 或 `.ris` 書目清單，裡面躺著幾十篇論文的 DOI。用瀏覽器一篇一篇點開下載很折磨人，但如果讓 AI 幫你抓，它又很容易被出版社反機器人擋下來，不然就是直接回你「EndNote 沒有命令列介面，只能手動點」。

其實 Windows 本機的 EndNote 2025 可以用非常乾淨的方式自動化，只是要避開一堆坑：不能直接把 `.enl` 當參數傳給 `EndNote.exe`（中文路徑會卡死）、不能用 `Ctrl+A`（切換視窗就會搶焦點失敗）、更絕對不能去動使用者累積多年的個人書目庫或 Windows 登錄檔。

這個專案同時是一個**零依賴 Go 原生 CLI（`endnote-ctl`）**與 **Agent Skill**，採用務實的**混合架構**：所有書目解析、`.bib` 轉 `.ris`、出版社分布預檢、`%PDF-` 檔案驗證與未命中 DOI 補抓清單都交給純 Go 單一執行檔（毫秒啟動、跨平台皆可跑）；只有在 Windows 實際操控 EndNote 2025 介面時，才透過最小化的 `pywinauto` / Win32 橋接層建立隔離的 `.enl` 資料庫、背景全選並觸發合法內建的 `Find Full Text`。

**目錄**：[它能幫你做什麼](#它能幫你做什麼) · [它怎麼運作](#它怎麼運作混合架構設計) · [出版社命中率邊界與合規聲明](#出版社命中率邊界與合規聲明) · [實戰演化與實測數據](#實戰演化與實測數據) · [進階：自己跑 CLI](#進階自己跑-cli) · [常見問題](#常見問題) · [檔案結構](#檔案結構) · [安裝](#安裝) · [版本演進](CHANGELOG.md)

---

## 它能幫你做什麼

| 你想做的事 | 直接這樣跟 Agent 說 |
|---|---|
| 批次抓論文全文（不動個人庫） | 「我有一份 `papers.ris`，幫我透過本機 EndNote 批次抓全文 PDF，不要動到我原本的資料庫」 |
| 先把 BibTeX 轉成 RIS 再抓 | 「幫我把 `refs.bib` 轉成 EndNote 可以匯入的 UTF-8 `.ris`，先檢查一下各出版社比例」 |
| 先看抓不抓得到再決定要不要跑 | 「幫我預檢一下 `top20.ris` 裡面有幾篇是 Elsevier，值不值得跑 Find Full Text」 |
| 盤點既有 EndNote 下載了哪些 PDF | 「幫我看一下 `study.enl` 裡面抓到幾份合法 PDF，有沒有抓到 HTML 錯誤頁」 |
| 整理沒抓到的論文清單去瀏覽器補抓 | 「把 `papers.ris` 跟抓到的 PDF 比對一下，列出沒抓到的論文跟可直接點的 DOI 連結」 |
| 排查為什麼抓完是 0 PDF | 「剛用 EndNote 抓完 16 篇 ScienceDirect 全都是 Found URL 跟 0 PDF，是不是腳本壞了？」 |
| 確認電腦環境有沒有裝齊 | 「幫我檢查這台電腦的 EndNote 2025 跟 pywinauto 環境準備好了沒」 |

不用背任何旗標，照平常講話的方式交代就好；Agent 會先做環境與出版社預檢，避免白等幾分鐘後才發現清單全是 ScienceDirect。

---

## 它怎麼運作（混合架構設計）

我們刻意把整個流程拆成兩層，讓每個工具只做它最擅長的事：

![using-endnote 混合架構與批次抓取工作流程](docs/diagrams/architecture-zh.png)

> 本架構流程圖由原生 Go 繪圖工具 `actflow` 自宣告式 YAML 編譯產生（[查看純向量 SVG](docs/diagrams/architecture-zh.svg) ｜ [YAML 流程定義](docs/diagrams/architecture-zh.yaml)）。

### 為什麼拆成「純 Go 核心 + 最小 Windows UIA 橋接」

- **Tier 0（純 Go 零依賴，`endnote-ctl`）**：涵蓋 `doctor`、`inspect-ris`、`bib2ris`、`list-pdfs`、`diff` 與 `run --dry-run`。零外部依賴、單一執行檔、啟動為毫秒級，在 Windows、macOS、Linux 上都能完整執行並接受 `go test -race` 跨平台 CI 驗證。
- **Tier 1（最小 Python `pywinauto` 橋接，`scripts/uia_bridge.py`）**：只負責 EndNote 2025 桌面互動（無參數啟動、關閉更新彈窗、英文介面偵測、建立隔離 `.enl`、匯入 UTF-8 `.ris`、跨行程 `VirtualAllocEx` + `LVM_SETITEMSTATE` 背景全選、觸發 `Find Full Text` 與條件輪詢 `SysTreeView32`）。我們刻意不硬把 `IUIAutomation` COM vtable 重寫進 Go，省去大量脆性底層綁定，同時由 Go 統一掌管路徑探測、參數防呆與事後報表。

### 三項非侵入式工程保障

1. **絕不動你原本的資料庫與登錄檔**：每次執行一律建立全新的隔離 `.enl` 檔案，不修改既有的 `.enl`，也不動 `HKCU\Software\ISI ResearchSoft\EndNote\Recent Libraries`；即便 EndNote 2025 啟動時自動開啟上次資料庫，橋接層也會鎖定新建立的視窗隔離操作。若偵測到電腦正開著 EndNote，會先拒絕啟動並提醒關閉。
2. **背景全選不搶滑鼠鍵盤**：不用容易失靈的 `Ctrl+A` 模擬按鍵，而是透過 Win32 `OpenProcess` + `VirtualAllocEx` + `WriteProcessMemory` 傳送 `LVM_SETITEMSTATE` 直接在背景全選 `SysListView32` 項目，過程你可以繼續切視窗做別的事。
3. **驗證 `%PDF-` 檔頭與精準差集**：下載完成後由 Go 逐一檢查前 5 個位元組是否為 `%PDF-` 且容量 >= 1 KB（直接剔除偽裝成 `.pdf` 的 HTML 403／Cloudflare 頁面），並自動與原始 `.ris` 比對，把沒抓到的論文整理成附 `https://doi.org/...` 連結的待補抓清單。

---

## 出版社命中率邊界與合規聲明

在校園／學術機構合法授權網路下實測 EndNote 2025 內建 `Find Full Text` 的真實表現如下（誠實揭露邊界，不誇大）：

| 出版社／DOI 前綴 | EndNote `Find Full Text` 實測表現 | 建議作法 |
| :--- | :--- | :--- |
| SpringerLink (`10.1007/`) | 高命中，實戰中通常直接 `Found PDF` 落盤 | 優先交給 `endnote-ctl run` 批次抓取 |
| Elsevier ScienceDirect (`10.1016/`) | 多數僅回傳 `Found URL` 或 `Not found`（0 PDF） | 執行前由 `inspect-ris` 先預警；建議優先查合法 OA／機構典藏，餘者依 `diff` 產出的 DOI 連結在瀏覽器下載 |
| ACM / Taylor & Francis / IEEE | 視校網直連與 OpenURL 設定而定，命中率浮動 | 可併入批次嘗試，未命中條目交回使用者瀏覽器處理 |

> **合規紅線聲明**：本工具僅自動化本機正版 EndNote 2025 內建的合法 `Find Full Text` 功能，**嚴禁且不包含**任何繞過 Cloudflare、驗證碼（CAPTCHA）、反機器人挑戰或付費牆的機制。使用者須自行遵守所屬機構與出版社的合法授權條款。

---

## 實戰演化與實測數據

這個工具源自真實碩士論文文獻收集的踩坑現場：早期 Python 初版在實戰中陸續暴露出 `--dry-run` 強制要求 `--library` 直接 exit 2、`check_env.py` 與 `find_full_text.py` 路徑探測分裂、硬索引 `[0]` 搭配盲等 `sleep` 容易 `IndexError`，以及跑完後仍得人工核對哪幾篇沒抓到。

重構為 Go 核心後，所有確定性管線均納入自動化測試與微基準測試（詳細演進脈絡見 [CHANGELOG.md](CHANGELOG.md) 與 [evals/eval-record.json](evals/eval-record.json)）：

| 指標 | 實測結果 | 驗證方式 |
| :--- | :--- | :--- |
| Go 測試整體語句覆蓋率 | **82.4%**（`internal/ris` 92.9%、`internal/pdf` 85.7%、`internal/env` 80.2%） | `go test -race -cover ./...`（Ubuntu + Windows CI） |
| RIS 解析與出版社分類吞吐 | **83.58 MB/s**（200 筆 RIS 僅 `0.41 ms`） | `BenchmarkParseRIS` (`i7-14700F`, `windows/amd64`) |
| BibTeX 轉標準 UTF-8 RIS 吞吐 | **81.73 MB/s**（200 筆 BibTeX 僅 `0.53 ms`） | `BenchmarkConvertBibTeX` (`i7-14700F`, `windows/amd64`) |
| PDF `%PDF-` 驗證與掃描速度 | **5.69 ms / 50 份 PDF** | `BenchmarkScanDirectory` |
| RIS 與 PDF 交叉比對與 DOI 報表 | **2.72 ms / 50 筆條目** | `BenchmarkBuildDiffReport` |
| 跨平台二進位體積 | 約 **2.6 MB**（零外部依賴，`-ldflags "-s -w"`） | 4 平台 Cross-Compile CI |

---

## 進階：自己跑 CLI

不用透過 Agent，你也可以直接在終端機操作 `endnote-ctl`（旗標放在位置參數前後皆可）：

```powershell
# 1. 環境分級預檢（檢查 EndNote 2025/21 四路徑、Python/pywinauto 與衝突進程）
endnote-ctl doctor
endnote-ctl doctor --json

# 2. 將 BibTeX 轉成 EndNote 相容的 UTF-8 RIS（保留機構作者內的 "and"）
endnote-ctl bib2ris refs.bib -o refs.ris

# 3. 預檢 RIS 語法、DOI 覆蓋率與出版社分布（跨平台可用，不需 --library）
endnote-ctl inspect-ris refs.ris
endnote-ctl run refs.ris --dry-run

# 4. 在 Windows 執行非侵入式 EndNote 2025 Find Full Text 並自動輸出 JSON 差集報表
endnote-ctl run refs.ris --library ".\endnote\batch.enl" --out-dir ".\fulltext" --json-report ".\endnote\report.json"

# 5. 唯讀檢驗既有 .enl 或 PDF 資料夾（不啟動 EndNote，核驗 %PDF- 檔頭）
endnote-ctl list-pdfs ".\endnote\batch.enl"
endnote-ctl list-pdfs ".\endnote\batch.enl" --json

# 6. 比對 RIS 與已下載 PDF，產出命中率與未命中 DOI 補抓清單
endnote-ctl diff refs.ris --pdfs ".\endnote\batch.enl" --out ".\endnote\missing-dois.json"

# 查看版本
endnote-ctl --version
```

完整的 `--json` 欄位規格請見 [SKILL.md](SKILL.md)。

---

## 常見問題

**Q：這個工具會修改我原本的 EndNote 資料庫或登錄檔嗎？**
不會。每次抓全文都強制建立獨立的 `.enl` 隔離資料庫；`list-pdfs` 與 `diff` 完全唯讀且不啟動 EndNote；若電腦已有執行中的 `EndNote.exe`，工具會直接中止並請你先關閉，確保你的個人資料庫零風險。

**Q：macOS 或 Linux 可以用嗎？**
Tier 0 的所有純 Go 功能（`doctor`、`inspect-ris`、`bib2ris`、`list-pdfs`、`diff`、`run --dry-run`）在 Windows、macOS（Apple Silicon / Intel）與 Linux 上都能直接執行；但 Tier 1 的實際桌面抓取（`run` 非 `--dry-run`）依賴 Windows UIA 與 Win32 訊息，僅支援 Windows 10/11 與英文介面 EndNote 2025。

**Q：EndNote 介面是中文版可以用嗎？**
目前 UIA 選單自動化僅針對**英文介面 EndNote 2025** 實測驗證。啟動後橋接腳本會第一時間檢查是否能找到 `File` / `References` 選單，若是其他語系會立即回報清楚提示並安全關閉，不會卡死或拋出晦澀錯誤。

**Q：為什麼不用純 Go 重寫 Windows UIA 自動化？**
Win32 COM `IUIAutomation` 在 Go 中需要手寫大量 vtable 與 32/64-bit `TVITEM` 結構綁定，維護成本高又脆弱；將所有確定性邏輯收斂到零依賴 Go 核心，把 Windows GUI 互動隔離在單一最小化 `scripts/uia_bridge.py`，是目前最穩健且易維護的工程取捨（詳見 [CHANGELOG.md](CHANGELOG.md)）。

---

## 檔案結構

```text
using-endnote/
├── README.md                  繁體中文使用與設計說明
├── README.en.md               English documentation
├── CHANGELOG.md               從 v0.1.0 Python 初版到 v1.0.0 Go 核心的完整演進歷程
├── LICENSE                    MIT License
├── SKILL.md                   給 Agent 載入的核心工作流與 JSON Schema 規格
├── .github/workflows/         自動化 CI（Ubuntu + Windows + 4 平台編譯）與 Release 發佈管線
├── docs/diagrams/             由 actflow 產出的中英文純向量架構流程圖（YAML / SVG / 2x PNG）
├── src/                       零依賴 Go 1.24 核心 CLI（endnote-ctl）與測試／基準測試
│   ├── go.mod
│   ├── main.go
│   ├── main_test.go
│   └── internal/
│       ├── ris/               UTF-8 RIS 解析預檢與 BibTeX-to-RIS 轉換器
│       ├── pdf/               %PDF- 魔數驗證、唯讀掃描與未命中 DOI 差集報表
│       ├── env/               4 路徑 EndNote 探測、Python/pywinauto 檢查與進程偵測
│       └── bridge/            Windows UIA 橋接呼叫層
├── scripts/
│   ├── uia_bridge.py          最小 Windows EndNote 2025 UIA / Win32 自動化橋接層
│   └── test_uia_bridge.py     橋接層純決策邏輯跨平台單元測試
├── reference/
│   └── uia-gotchas.md         EndNote 2025 視窗控制項 ID 與 UIA 踩坑技術筆記
└── evals/
    ├── evals.json             去敏行為評測集（含出版社預警與負向觸發）
    └── eval-record.json       演化假設與實測驗證紀錄
```

---

## 安裝

### 前置需求

- **Tier 0（跨平台純 Go 工具）**：無額外依賴，下載單一執行檔即可使用。
- **Tier 1（Windows EndNote 2025 實際抓全文）**：Windows 10/11、正版授權本機 EndNote 2025（英文介面）、校園／機構合法網路、Python 3.8+ 與 `pywinauto`（`python -m pip install --user pywinauto`）。

### 方式一：從 GitHub Releases 下載執行檔並放入 `PATH`（免安裝 Go）

1. 前往 [Releases](https://github.com/AcaiHi/using-endnote/releases) 下載對應作業系統的二進位檔，重新命名為 `endnote-ctl`（Windows 為 `endnote-ctl.exe`），放入任一已加入 `PATH` 的目錄（例如 `%USERPROFILE%\bin` 或 `~/.local/bin`）。`endnote-ctl` 已透過 `//go:embed` 內嵌最小 UIA 橋接腳本，單檔即可獨立運作（也支援 `--bridge` / `ENDNOTE_BRIDGE` 覆寫）。
2. 如需同時作為 Agent Skill 使用，將本專案 clone 至你的 Agent 技能目錄即可。

### 方式二：從原始碼自行編譯並安裝到 `PATH`（需 Go 1.24+）

```bash
git clone https://github.com/AcaiHi/using-endnote.git
cd using-endnote/src
# 安裝至 GOPATH/bin（確認 $(go env GOPATH)/bin 已加入 PATH）
go build -ldflags "-s -w -X main.version=v1.0.1" -o "$(go env GOPATH)/bin/endnote-ctl" .   # Windows 請加上 .exe 副檔名

# 選用：執行完整回歸測試與競態檢查
go test -race -v ./...
```

裝好之後執行 `endnote-ctl doctor` 確認環境，接著就可以直接跟 Agent 說「幫我預檢並透過 EndNote 抓這份 `.ris` 的全文 PDF」開始使用。
