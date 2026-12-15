# using-endnote: Non-Intrusive EndNote 2025 Find Full Text CLI & Agent Skill

[![CI](https://github.com/AcaiHi/using-endnote/actions/workflows/ci.yml/badge.svg)](https://github.com/AcaiHi/using-endnote/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/AcaiHi/using-endnote)](https://github.com/AcaiHi/using-endnote/releases)
[![Go](https://img.shields.io/badge/Go-1.24-00ADD8?logo=go&logoColor=white)](src/go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)

[繁體中文](README.md) | **English**

When writing a thesis or literature review, you often end up with a `.bib` or `.ris` file holding dozens of DOIs. Downloading PDFs one by one in a browser is tedious, yet asking an AI agent to fetch them directly either hits publisher anti-bot walls or gets an instant refusal ("EndNote has no CLI; you have to click manually").

Windows EndNote 2025 can actually be automated cleanly, as long as you dodge several real-world traps: never pass `.enl` paths on the command line (CJK paths hang startup), never send `Ctrl+A` (it breaks whenever focus shifts), and never touch the user's personal library or Windows registry.

This project ships both a **zero-dependency native Go CLI (`endnote-ctl`)** and an **Agent Skill** built around a pragmatic **hybrid architecture**: all deterministic bibliography work (`.bib` to `.ris`, RIS syntax & publisher pre-checks, `%PDF-` magic-header validation, and missing-DOI diff reporting) lives in a single cross-platform Go binary, while live Windows EndNote 2025 desktop control is isolated into a minimal `pywinauto` / Win32 bridge that operates inside a fresh, isolated `.enl` library and drives only EndNote's built-in `Find Full Text`.

**Contents**: [What It Does](#what-it-does) · [How It Works](#how-it-works-hybrid-architecture) · [Publisher Hit-Rate Boundaries & Compliance](#publisher-hit-rate-boundaries--compliance) · [Evolution & Benchmarks](#evolution--benchmarks) · [CLI Quick Reference](#cli-quick-reference) · [FAQ](#faq) · [Project Structure](#project-structure) · [Installation](#installation) · [Changelog](CHANGELOG.md)

---

## What It Does

| What you want to do | Just tell your Agent |
|---|---|
| Batch-fetch full-text PDFs safely | "Fetch full-text PDFs for `papers.ris` via local EndNote without touching my existing library." |
| Convert BibTeX to RIS first | "Convert `refs.bib` to UTF-8 `.ris` for EndNote and check the publisher breakdown." |
| Pre-check before launching EndNote | "Inspect `top20.ris` first and tell me how many entries are Elsevier before running Find Full Text." |
| Audit an existing EndNote library | "Check how many valid PDFs are inside `study.enl` and flag any HTML error stubs." |
| Generate a manual follow-up DOI list | "Diff `papers.ris` against the downloaded PDFs and list the missing papers with clickable DOI links." |
| Diagnose a 0-PDF Elsevier run | "EndNote returned 0 PDFs and only Found URL / Not found on 16 ScienceDirect papers—is the script broken?" |
| Verify local machine readiness | "Check whether EndNote 2025 and pywinauto are ready on this machine." |

You do not need to memorize flags. The agent inspects the environment and publisher distribution upfront so you never waste minutes waiting on an all-ScienceDirect batch.

---

## How It Works (Hybrid Architecture)

The pipeline is intentionally split into two tiers so each layer handles what it does best:

![using-endnote Hybrid Architecture & Find Full Text Workflow](docs/diagrams/architecture-en.png)

> Architecture diagram compiled from declarative YAML using the native Go tool `actflow` ([view pure-vector SVG](docs/diagrams/architecture-en.svg) | [YAML source](docs/diagrams/architecture-en.yaml)).

### Why a Pure-Go Core + Minimal Windows UIA Bridge

- **Tier 0 (Zero-Dependency Go Core, `endnote-ctl`)**: Powers `doctor`, `inspect-ris`, `bib2ris`, `list-pdfs`, `diff`, and `run --dry-run`. Compiles to a single ~2.6 MB binary with millisecond startup, runs identically on Windows, macOS, and Linux, and is tested with `go test -race` in CI.
- **Tier 1 (Minimal Python `pywinauto` Bridge, `scripts/uia_bridge.py`)**: Strictly scoped to Windows EndNote 2025 GUI control (zero-arg launch, update modal dismissal, English-UI guard, isolated `.enl` creation, UTF-8 RIS import, cross-process `VirtualAllocEx` + `LVM_SETITEMSTATE` background select-all, `Find Full Text` invocation, and guarded `SysTreeView32` polling). Keeping COM `IUIAutomation` out of Go avoids brittle vtable boilerplate while Go owns discovery, validation, and reporting.

### Three Non-Intrusive Safety Guarantees

1. **Zero interference with personal libraries or registry**: Always creates a brand-new isolated `.enl` library, never edits existing `.enl` files, and never modifies `HKCU\Software\ISI ResearchSoft\EndNote\Recent Libraries`; even when EndNote 2025 auto-opens a prior library at startup, the bridge isolates menu and popup actions strictly to the newly created library window. Refuses to launch if `EndNote.exe` is already running.
2. **Background selection without stealing focus**: Instead of sending `Ctrl+A`, allocates an `LVITEM` struct inside the EndNote process via `OpenProcess` + `VirtualAllocEx` + `WriteProcessMemory` and sends `LVM_SETITEMSTATE`, allowing you to keep working in other windows.
3. **Magic-header `%PDF-` verification and actionable diff**: Every downloaded file is checked for the 5-byte `%PDF-` header and `>= 1 KB` size (immediately rejecting HTML 403 / Cloudflare responses saved as `.pdf`), then cross-referenced against the original `.ris` to emit clickable `https://doi.org/...` links for anything still missing.

---

## Publisher Hit-Rate Boundaries & Compliance

Measured behavior of EndNote 2025's built-in `Find Full Text` on a licensed university/academic network:

| Publisher / DOI Prefix | Observed EndNote `Find Full Text` Behavior | Recommended Workflow |
| :--- | :--- | :--- |
| SpringerLink (`10.1007/`) | High hit rate; usually lands directly as `Found PDF` | Run through `endnote-ctl run` first |
| Elsevier ScienceDirect (`10.1016/`) | Typically returns `Found URL` or `Not found` (0 PDFs) | Warned upfront by `inspect-ris`; check legal OA/repositories or download interactively via the `doi.org` links from `diff` |
| ACM / Taylor & Francis / IEEE | Varies depending on campus IP & OpenURL resolver | Include in batch run; handle misses in browser via `diff` report |

> **Compliance Notice**: This tool strictly automates EndNote 2025's built-in, licensed `Find Full Text` workflow. It **never** bypasses Cloudflare, CAPTCHAs, anti-bot challenges, or paywalls. Users are responsible for complying with their institutional and publisher license agreements.

---

## Evolution & Benchmarks

Born from real thesis literature collection, the early Python baseline exposed several sharp edges: `--dry-run` crashed with exit code 2 unless `--library` was supplied, EndNote path discovery diverged between `check_env.py` and `find_full_text.py`, raw `[0]` indexing with fixed sleeps caused cryptic `IndexError` crashes, and users still had to manually cross-check which DOIs were missing after a run.

Moving all deterministic stages into Go resolved these issues and unlocked reproducible testing and benchmarks (full history in [CHANGELOG.md](CHANGELOG.md) and [evals/eval-record.json](evals/eval-record.json)):

| Metric | Measured Result | Verification |
| :--- | :--- | :--- |
| Go statement coverage | **82.4%** (`internal/ris` 92.9%, `internal/pdf` 85.7%, `internal/env` 80.2%) | `go test -race -cover ./...` (Ubuntu + Windows CI) |
| RIS parsing & DOI classification | **83.58 MB/s** (`0.41 ms` for 200 records) | `BenchmarkParseRIS` (`i7-14700F`, `windows/amd64`) |
| BibTeX to UTF-8 RIS conversion | **81.73 MB/s** (`0.53 ms` for 200 entries) | `BenchmarkConvertBibTeX` (`i7-14700F`, `windows/amd64`) |
| `%PDF-` verification & scan | **5.69 ms / 50 PDFs** | `BenchmarkScanDirectory` |
| RIS-to-PDF diff & DOI report | **2.72 ms / 50 records** | `BenchmarkBuildDiffReport` |
| Binary footprint | ~**2.6 MB** (zero external deps, `-ldflags "-s -w"`) | 4-platform Cross-Compile CI |

---

## CLI Quick Reference

All subcommands accept flags before or after positional arguments:

```bash
# 1. Tiered environment check (4-path EndNote discovery, Python/pywinauto, running PIDs)
endnote-ctl doctor
endnote-ctl doctor --json

# 2. Convert BibTeX to EndNote-ready UTF-8 RIS (preserves corporate authors with "and")
endnote-ctl bib2ris refs.bib -o refs.ris

# 3. Pre-check RIS syntax, DOI coverage, and publisher mix (cross-platform; no --library needed)
endnote-ctl inspect-ris refs.ris
endnote-ctl run refs.ris --dry-run

# 4. Run non-intrusive Windows EndNote 2025 Find Full Text + structured JSON diff report
endnote-ctl run refs.ris --library "./endnote/batch.enl" --out-dir "./fulltext" --json-report "./endnote/report.json"

# 5. Read-only PDF audit of an .enl library or folder (%PDF- magic-header check, no EndNote launch)
endnote-ctl list-pdfs "./endnote/batch.enl"
endnote-ctl list-pdfs "./endnote/batch.enl" --json

# 6. Cross-reference RIS entries against downloaded PDFs and export missing DOI URLs
endnote-ctl diff refs.ris --pdfs "./endnote/batch.enl" --out "./endnote/missing-dois.json"

# Check version
endnote-ctl --version
```

Full `--json` field schemas are documented in [SKILL.md](SKILL.md).

---

## FAQ

**Q: Will this modify my personal EndNote library or Windows registry?**
No. Every run creates a brand-new isolated `.enl` library. `list-pdfs` and `diff` are strictly read-only and never launch EndNote. If an `EndNote.exe` process is already running, the CLI refuses to proceed and asks you to close it first.

**Q: Does it run on macOS or Linux?**
All Tier 0 pure-Go commands (`doctor`, `inspect-ris`, `bib2ris`, `list-pdfs`, `diff`, `run --dry-run`) run natively on Windows, macOS (Apple Silicon and Intel), and Linux. Tier 1 live desktop fetching (`run` without `--dry-run`) depends on Windows UIA/Win32 and requires Windows 10/11 with English-UI EndNote 2025.

**Q: What if my EndNote UI is not in English?**
The UIA bridge currently targets English-UI EndNote 2025. Immediately after launch it checks for `File` / `References` menus (or `Create a new library`); if not found, it exits cleanly with a clear message instead of hanging or raising an `IndexError`.

**Q: Why keep a minimal Python `pywinauto` bridge instead of rewriting UIA in Go?**
Driving COM `IUIAutomation` directly from Go requires extensive manual vtable bindings and 32/64-bit `TVITEM` marshalling. Putting all deterministic logic into a zero-dependency Go binary while keeping Windows GUI interaction inside a single minimal `scripts/uia_bridge.py` yields the cleanest balance of speed, testability, and maintainability (see [CHANGELOG.md](CHANGELOG.md)).

---

## Project Structure

```text
using-endnote/
├── README.md                  Traditional Chinese documentation
├── README.en.md               English documentation
├── CHANGELOG.md               Evolution history from v0.1.0 Python baseline to v1.0.0 Go core
├── LICENSE                    MIT License
├── SKILL.md                   Agent workflow specification and JSON schemas
├── .github/workflows/         CI (Ubuntu + Windows + 4-platform build) and Release workflows
├── docs/diagrams/             Bilingual pure-vector actflow diagrams (YAML / SVG / 2x PNG)
├── src/                       Zero-dependency Go 1.24 CLI (endnote-ctl), tests & benchmarks
│   ├── go.mod
│   ├── main.go
│   ├── main_test.go
│   └── internal/
│       ├── ris/               UTF-8 RIS inspector & BibTeX-to-RIS converter
│       ├── pdf/               %PDF- validator, read-only scanner & missing-DOI diff report
│       ├── env/               4-path EndNote discovery, Python/pywinauto & PID checks
│       └── bridge/            Windows UIA bridge runner
├── scripts/
│   ├── uia_bridge.py          Minimal Windows EndNote 2025 UIA / Win32 bridge
│   └── test_uia_bridge.py     Cross-platform unit tests for bridge pure decision helpers
├── reference/
│   └── uia-gotchas.md         EndNote 2025 dialog control IDs & UIA engineering notes
└── evals/
    ├── evals.json             De-identified behavioral evaluation scenarios
    └── eval-record.json       Recorded hypothesis & verification evidence
```

---

## Installation

### Prerequisites

- **Tier 0 (cross-platform pure Go CLI)**: Zero runtime dependencies; download the single binary.
- **Tier 1 (live Windows EndNote 2025 fetching)**: Windows 10/11, licensed local EndNote 2025 (English UI), campus/institutional network access, Python 3.8+, and `pywinauto` (`python -m pip install --user pywinauto`).

### Option 1: Download Prebuilt Binary from GitHub Releases into `PATH` (No Go Required)

1. Download the matching binary from [Releases](https://github.com/AcaiHi/using-endnote/releases), rename it to `endnote-ctl` (`endnote-ctl.exe` on Windows), and place it in any directory on your `PATH` (for example `%USERPROFILE%\bin` or `~/.local/bin`). `endnote-ctl` embeds the minimal UIA bridge via `//go:embed`, so the single binary works standalone from any `PATH` directory (while still honoring `--bridge` / `ENDNOTE_BRIDGE` overrides).
2. To also install as an Agent Skill, clone this repository into your Agent skills directory.

### Option 2: Build from Source into `PATH` (Requires Go 1.24+)

```bash
git clone https://github.com/AcaiHi/using-endnote.git
cd using-endnote/src
# Install into GOPATH/bin (ensure $(go env GOPATH)/bin is on your PATH)
go build -ldflags "-s -w -X main.version=v1.0.1" -o "$(go env GOPATH)/bin/endnote-ctl" .   # append .exe on Windows

# Optional: verify the full test suite with race detector
go test -race -v ./...
```

Run `endnote-ctl doctor` to verify your setup, then ask your Agent to pre-check and fetch full-text PDFs from your `.ris` or `.bib` files.
