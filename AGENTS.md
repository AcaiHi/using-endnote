# AGENTS.md — using-endnote

## Mission & Scope
- Single responsibility: inspect RIS/BibTeX files, verify downloaded PDFs, and automate EndNote Find Full Text via `endnote-ctl`.
- Core deliverables: `endnote-ctl` Go CLI (`src/`), embedded Windows UIA bridge (`scripts/`), `SKILL.md`, `reference/`, and bilingual docs.
- Source of truth: modify Tier 0/UIA orchestration in `src/` and `scripts/`, plus rules in `SKILL.md`; keep `evals/eval-record.json` current.

## Non-Goals (Out of Scope)
- Do not bypass Cloudflare, CAPTCHAs, or publisher paywalls; automate only EndNote's built-in Find Full Text workflow.
- Do not perform multi-source literature search synthesis or thesis Word/PDF compilation (use `writing-thesis`).
- Move publisher hit-rate notes and bridge details to `reference/` instead of bloating `SKILL.md`.

## Engineering & Hygiene Red Lines
- Run `go vet ./...` and `go test -race -count=1 ./...` in `src/` before pushing.
- Run `skill-lint check . --profile oss-skill --git-log --strict` (zero Emoji, zero PII, zero `Co-Authored-By`).
- Never push binaries, user `.enl` libraries, or machine-local paths; keep `SKILL.md` concise and `PATH`-based.
