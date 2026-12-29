# 76 — Competition and Market Analysis

Synthesizes a bounded, locally captured source set into a **traceable, dated, reviewer-gated `MarketBrief`** — built with **Go** and **Google ADK Go v2.2.0** (`gemini-flash-latest` default, override via `ADK_MODEL`).

It runs **both** deterministically offline (zero API key required, sub-millisecond synthesis) and through a live ADK Go v2.2.0 multi-source session restricted strictly to local tools (no web browsing).

## Architecture

```mermaid
flowchart LR
    A["testdata/sources.json<br/>(CapturedSource[])"] --> B["adapters/source_capture.go<br/>Local Capture · URL/Text Norm ·<br/>Confidential Scan · Quality · Taxonomy"]
    B --> C["analysis.go<br/>Deduplicate · Staleness · Gaps ·<br/>Traceability Validator · Approval Gate"]
    C --> D["adapters/report.go<br/>Markdown & JSON Renderers"]
    C --> E["adk_agent.go<br/>ADK Go v2.2.0 LLMAgent<br/>Local FunctionTools Only"]
    D --> F["CLI (main.go)"]
    E --> F
```

## Project Structure

```text
76-competition-market-analysis/
├── main.go                          # CLI entrypoint (-mode=local|adk|auto, -approve, -format, -out)
├── schema.go                        # Domain contract (CapturedSource -> MarketBrief) & sentinel errors
├── analysis.go                      # Deduplication, synthesis, traceability validation & approval gate
├── adk_agent.go                     # ADK Go v2.2.0 agent, bounded local tools & session runner
├── adapters/
│   ├── source_capture.go            # Local capture (blocks URLs), normalization, secret scan, quality & taxonomy
│   ├── report.go                    # JSON and Markdown report adapters
│   └── source_capture_test.go       # Adapter unit tests
├── testdata/
│   └── sources.json                 # 8-source fixture covering duplicates, stale, rumor, gaps & confidential data
├── main_test.go                     # End-to-end, safety, approval gate, ADK boundary & CLI tests
├── odd/tasks/
│   └── competition-market-analysis.md
└── go.mod
```

## Contract

### Input (`CapturedSource`)

```json
{
  "id": "src-001",
  "URL": "https://nordicgrid.example/pricing?utm_source=newsletter",
  "capturedAt": "2026-12-10",
  "publisher": "NordicGrid Official",
  "sourceType": "pricing_page",
  "competitor": "NordicGrid",
  "confidential": false,
  "tags": ["enterprise", "pricing", "cloud"],
  "text": "NordicGrid Business plan costs $49/seat/month with annual billing..."
}
```

### Output (`MarketBrief`)

Top-level fields include:
- `competitors[]` — summarized observations, sources, claim counts, and `missingFields[]`
- `claims[]` — deduplicated claims with `evidenceIds[]`, `sourceIds[]`, `latestCapturedAt`, `confidence`, and `duplicateCount`
- `evidence[]` — captured source ID, canonical URL, `capturedAt` date, excerpt, quality score, and `stale` flag
- `gaps[]` — explicit `stale_source`, `unsupported_conclusion`, `confidential_data_blocked`, and `missing_evidence` items
- `asOf` — reference synthesis date (`YYYY-MM-DD`)
- `staleSources[]`, `rejectedSources[]`, `qualitySummary`, `taxonomy`, `approval`, `disclaimer`

## Quickstart

### 1. Deterministic Local Brief (Offline, Instant)

```bash
go run . -mode=local -sources=testdata/sources.json -as-of=2026-12-29
```

JSON output:

```bash
go run . -mode=local -sources=testdata/sources.json -as-of=2026-12-29 -format=json
```

### 2. Reviewer-Approved Publication Gate

```bash
go run . -mode=local -sources=testdata/sources.json -as-of=2026-12-29 \
  -approve -reviewer="maria-reviewer" -notes="Verified all citations" \
  -format=markdown -out=brief.md
```

Attempting `-approve` without `-reviewer` fails fast. Programmatically, `PublishBrief` refuses any brief whose `approval.status` is not `approved`.

### 3. Live ADK Go v2.2.0 Session (Gemini)

```bash
export GOOGLE_API_KEY="your-key"
export ADK_MODEL="gemini-flash-latest" # optional override
go run . -mode=adk -sources=testdata/sources.json \
  -prompt="Analyze these captured market sources, compare competitors, and list evidence gaps. Do not browse beyond the supplied sources."
```

You can also use `-mode=auto`, which runs `adk` when `GOOGLE_API_KEY` is set and falls back transparently (with an stderr notice) to `local` otherwise.

## CLI Flags

| Flag | Default | Description |
| --- | --- | --- |
| `-mode` | `local` | `local` (deterministic offline), `adk` (live Gemini ADK session), or `auto` |
| `-sources` | `testdata/sources.json` | Local JSON file of `CapturedSource` records (remote URLs rejected) |
| `-as-of` | current UTC date | Reference date (`YYYY-MM-DD` or RFC3339) |
| `-max-age-days` | `90` | Staleness threshold in days |
| `-format` | `markdown` | Output format for local mode: `markdown` or `json` |
| `-title` | `Competition and Market Analysis Brief` | Brief title |
| `-approve` | `false` | Record reviewer approval and enforce the publication gate |
| `-reviewer` | `""` | Reviewer identifier (required when `-approve` is set) |
| `-notes` | `""` | Optional approval notes |
| `-prompt` | sample no-browse prompt | Prompt passed to the ADK agent |
| `-out` | stdout | Optional output file path |

## Safety & Quality Guarantees

- **No browsing boundary:** `adapters.LoadLocalSourceFile` rejects `http://`, `https://`, and `ftp://` inputs, and `NewMarketAnalysisAgent` exposes only three local tools (`list_captured_sources`, `get_captured_source`, `build_market_brief`).
- **Confidential data quarantine:** Sources flagged `confidential: true` or matching internal/secret patterns (`[INTERNAL]`, API keys, tokens, private keys) are blocked before synthesis and never leaked in reasons or reports.
- **Claim deduplication with provenance:** Canonical URL normalization (strips tracking parameters, fragments, trailing slashes), SHA-256 content hashes, and normalized claim keys merge duplicates while preserving every linked `sourceId` and `capturedAt` date.
- **Explicit uncertainty:** Stale sources, speculative/unconfirmed conclusions, and missing competitor coverage fields (`pricing`, `sla`, `security`) surface explicitly in `gaps[]`.
- **Traceability guard:** `ValidateBriefTraceability` and `ValidateADKBriefReferences` reject any claim referencing missing, unsupplied, or date-mismatched evidence.

## Testing

```bash
go test -race -v ./...
go vet ./...
```

## Done When

- [x] Every market claim has a captured source and date.
- [x] Gaps and stale sources are explicit.
- [x] The agent cannot browse or introduce unsupplied facts.
- [x] A reviewer approves the brief before distribution.
