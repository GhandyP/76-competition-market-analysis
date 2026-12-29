# Competition and Market Analysis (Case 76)

Portfolio-grade standalone Go + ADK Go v2.2.0 application synthesizing captured local market sources into a traceable, reviewer-gated `MarketBrief`.
Branch: `feat/competition-market-analysis` | Delivery: `ask-on-risk` | Test runner: `go test -race ./...`

## Specs

- **S1 — Portfolio quality and full fidelity:** "vamos a hacer un odd para hacer este programa para mi portafolio de gtihub como siempre , con un x100 de velocidad y sin perder elementos , estructuras y calidad". Keep every element, target file, contract field, safety boundary, and "Done when" criterion from the baseline `README.md`.
- **S2 — Standalone Go module & ADK Go v2.2.0:** Initialize a standalone `go.mod` (`github.com/GhandyP/76-competition-market-analysis`) pinned to cached `google.golang.org/adk/v2 v2.2.0` (`go 1.26.5`) because `github.com/GhandyP/adk-go-enterprise-cookbook/internal/adkhelper` is not present inside this directory (assumption: standalone portfolio repository).
- **S3 — Domain contract (`schema.go`):** Define `CapturedSource{URL, capturedAt, text}` (plus `id`, `publisher`, `sourceType`, `confidential`, `tags`) -> `MarketBrief{competitors[], claims[], evidence[], gaps[], asOf}` (plus `staleSources[]`, `rejectedSources[]`, `qualitySummary`, `taxonomy`, `approval`, `disclaimer`).
- **S4 — Domain boundary & adapters (`adapters/`):** Provide local source capture (rejecting live HTTP/HTTPS browsing), URL/text normalization, confidential internal data detection/quarantine, source-quality scoring, market taxonomy classification, and Markdown/JSON report adapters.
- **S5 — Core synthesis engine (`analysis.go`):** Deduplicate canonicalized sources and duplicate claims across sources while preserving all evidence links, flag stale sources relative to `asOf` and `maxAgeDays`, surface unsupported conclusions and missing competitor coverage as explicit `gaps[]`, guarantee every accepted claim has >= 1 captured source ID and date, and block publication (`PublishBrief`) unless a reviewer approved the brief.
- **S6 — ADK layer & CLI (`adk_agent.go`, `main.go`):** Wire ADK Go `v2.2.0` (`llmagent.New`, `gemini.NewModel`, `runner.NewInMemory` multi-source session, `ADK_MODEL` override defaulting to `gemini-flash-latest`) with strictly bounded local `functiontool.New` tools (zero browsing tools) and an output traceability validator. Provide explicit CLI modes (`-mode=local|adk|auto`, `-sources`, `-as-of`, `-max-age-days`, `-format=markdown|json`, `-approve`, `-reviewer`, `-notes`, `-prompt`, `-out`).
- **S7 — Fixtures, safety tests & documentation (`testdata/sources.json`, `main_test.go`, `README.md`):** Include a local source fixture exercising fresh competitors, duplicate URLs, duplicate claims, stale dates, unsupported conclusions, missing evidence gaps, and confidential internal data. Cover every rule with deterministic tests (including ADK agent construction/tool boundary and reviewer approval gate) using `go test -race ./...` and `go vet ./...`. Update `README.md` with architecture, quickstart, flags, contract, and safety guarantees.

## Tasks

- **T1** (`S1`, `S2`, `S3`) — Route: inline (shared types, standalone module). Status: done (`dc43bfd`). Created `.gitignore`, `go.mod`, `go.sum`, and `schema.go`.
- **T2** (`S1`, `S4`, `S5`) — Route: inline (tightly coupled to `schema.go`). Status: done (`d713fff`). Implemented `adapters/source_capture.go`, `adapters/report.go`, and `analysis.go`.
- **T3** (`S1`, `S6`) — Route: inline. Status: done (`88098d4`). Implemented `adk_agent.go` and updated `main.go` CLI.
- **T4** (`S1`, `S7`) — Route: inline. Status: done (`c197898`). Added `testdata/sources.json`, `adapters/source_capture_test.go`, and `main_test.go`. Verified `go test -race -count=1 ./...` and `go vet ./...` pass.
- **T5** (`S1`, `S7`) — Route: inline. Status: done (`c197898`). Updated `README.md`, verified binary build, and recorded final ODD log.

## Log

- **L1 (2026-12-29):** Original user request verbatim:
  `mira vamos a hacer un odd para hacer este programa para mi portafolio de gtihub como siempre , con un x100 de velocidad y sin perder elementos , estructuras y calidad`
- **L2 (2026-12-29):** Exploration verified the workspace contains only `README.md` (65 lines) and `main.go` (21 lines), with no `.git` and no `go.mod`. Parent module `github.com/GhandyP/adk-go-enterprise-cookbook/internal/adkhelper` is not mounted in the workspace. Local Go cache contains `google.golang.org/adk/v2@v2.2.0` and `toolchain@v0.0.1-go1.26.5.linux-amd64`, enabling full offline build and test.
- **L3 (2026-12-29):** Baseline stub committed on `main` (`354722c`); feature branch `feat/competition-market-analysis` created for work-unit commits. Delivery strategy cached as `ask-on-risk`.
- **L4 (2026-12-29):** Verification pass 1 (`go mod tidy`, `gofmt -l .`, `go vet ./...`, `go test -race -v ./...`, `go run . -mode=local`) exited 0 across both packages (`github.com/GhandyP/76-competition-market-analysis` and `adapters`). Live `adk` mode against Gemini API was not invoked (no `GOOGLE_API_KEY` in sandbox); explicit failure path verified via unit/CLI tests.
- **L5 (2026-12-29):** Caught and fixed a subtle RE2 leftmost-first regex order bug in `priceCueRE` (`mo|month` matched `$49/seat/mo` instead of `$49/seat/month`); pinned both `NordicGrid` (`$49/seat/month`) and `VektorCloud` (`$29/seat/month`) in `TestAnalyzeFixtureEndToEnd`. Re-ran `go test -race -count=1 ./... && go vet ./... && go build`: exit 0 (`root` 1.441s, `adapters` 1.028s).
- **L6 (2026-12-29):** Work-unit commits completed locally on `feat/competition-market-analysis`: `dc43bfd` (T1), `d713fff` (T2), `88098d4` (T3), `c197898` (T4+T5). Risk: none on external/existing consumers (greenfield standalone module); no push/PR performed.
