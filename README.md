# 76 — Competition and market analysis

## Goal

Synthesize a small, already-captured source set into a traceable market brief.

## Run the current prototype

From this case directory:

```bash
export GOOGLE_API_KEY="your-key"
go run .
```

The shared `internal/adkhelper.Run` uses ADK Go v2.2.0, Gemini, and `gemini-flash-latest`; set `ADK_MODEL` to override the model.

Sample prompt:

```text
Analyze these captured market sources, compare competitors, and list evidence gaps. Do not browse beyond the supplied sources.
```

## What exists now

- `main.go (exists)` sends source text to one focused Gemini ADK agent. It has no source metadata, claim/evidence map, deduplication, or update timestamp. This is intentionally text-only: it does not scrape the web or make a market decision.

## Missing elements

- **Contract:** Define `CapturedSource{URL, capturedAt, text}` -> `MarketBrief{competitors[], claims[], evidence[], gaps[], asOf}`.
- **ADK layer:** Add source retrieval/deduplication, structured synthesis, and a multi-source session; do not allow unrestricted browsing in the first slice.
- **Domain boundary:** Add capture, normalization, source-quality, market taxonomy, and report adapters.
- **Fixtures and safety:** Test duplicate claims, stale sources, unsupported conclusions, and confidential internal data.

## Target structure

```text
76-competition-market-analysis/
├── main.go (exists)
├── README.md (exists)
├── schema.go (next)
├── analysis.go (next)
├── adapters/source_capture.go (next)
├── testdata/sources.json (next)
└── main_test.go (next)
```

## Implementation order

1. Define source, claim, competitor, evidence, gap, and as-of types.
2. Capture and deduplicate a small local source set.
3. Generate a structured brief with one evidence link per claim.
4. Test stale dates, duplicate claims, and missing evidence.
5. Publish only a dated, reviewer-approved market brief.

## Done when

- [ ] Every market claim has a captured source and date.
- [ ] Gaps and stale sources are explicit.
- [ ] The agent cannot browse or introduce unsupplied facts.
- [ ] A reviewer approves the brief before distribution.

## Next improvement

Create `CapturedSource` and a five-source local fixture.
