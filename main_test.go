package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GhandyP/76-competition-market-analysis/adapters"
)

func fixedAsOf() time.Time {
	return time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
}

func TestAnalyzeFixtureEndToEnd(t *testing.T) {
	t.Parallel()

	raw, err := LoadCapturedSources("testdata/sources.json")
	if err != nil {
		t.Fatalf("LoadCapturedSources failed: %v", err)
	}
	if len(raw) != 8 {
		t.Fatalf("expected 8 fixture records, got %d", len(raw))
	}

	cfg := DefaultAnalysisConfig(fixedAsOf())
	brief, err := AnalyzeSources(raw, cfg)
	if err != nil {
		t.Fatalf("AnalyzeSources failed: %v", err)
	}

	if brief.AsOf != "2026-12-29" {
		t.Fatalf("expected asOf 2026-12-29, got %q", brief.AsOf)
	}
	if brief.Approval.Status != ApprovalPending {
		t.Fatalf("expected pending approval, got %q", brief.Approval.Status)
	}

	// Verify deduplication, staleness, and confidential quarantine counts.
	qs := brief.QualitySummary
	if qs.TotalInput != 8 || qs.Deduplicated != 1 || qs.RejectedConfidential != 1 || qs.Stale != 1 || qs.Accepted != 6 {
		t.Fatalf("unexpected quality summary: %+v", qs)
	}

	// Confidential secret must NEVER leak into rendered outputs.
	mdBytes, err := RenderBrief(brief, "markdown")
	if err != nil {
		t.Fatalf("RenderBrief markdown failed: %v", err)
	}
	jsonBytes, err := RenderBrief(brief, "json")
	if err != nil {
		t.Fatalf("RenderBrief json failed: %v", err)
	}
	for _, out := range []string{string(mdBytes), string(jsonBytes)} {
		if strings.Contains(out, "SECRET_DO_NOT_LEAK_1234567890") {
			t.Fatal("confidential secret leaked into brief output")
		}
	}

	// Duplicate claim across src-001 and src-004 must merge into a single claim with two sources.
	var foundMerged bool
	for _, cl := range brief.Claims {
		if strings.Contains(cl.Statement, "$49/seat/month") {
			if cl.DuplicateCount != 1 || len(cl.SourceIDs) != 2 || len(cl.EvidenceIDs) != 2 {
				t.Fatalf("expected merged duplicate claim with 2 sources and duplicateCount=1, got %+v", cl)
			}
			foundMerged = true
		}
		if strings.Contains(strings.ToLower(cl.Statement), "rumored") {
			t.Fatalf("unsupported rumor claim must not be promoted to verified claims: %+v", cl)
		}
	}
	if !foundMerged {
		t.Fatal("expected merged NordicGrid pricing claim")
	}

	// Verify stale source, unsupported conclusion, confidential block, and missing coverage gaps exist.
	gapKinds := make(map[string]int)
	for _, g := range brief.Gaps {
		gapKinds[g.Kind]++
	}
	for _, requiredKind := range []string{"stale_source", "unsupported_conclusion", "confidential_data_blocked", "missing_evidence"} {
		if gapKinds[requiredKind] == 0 {
			t.Fatalf("expected at least one gap of kind %q, got %v", requiredKind, gapKinds)
		}
	}

	// Verify full pricing unit capture for competitors.
	for _, comp := range brief.Competitors {
		if comp.Name == "NordicGrid" && comp.PricingTier != "$49/seat/month" {
			t.Fatalf("expected NordicGrid pricingTier $49/seat/month, got %q", comp.PricingTier)
		}
		if comp.Name == "VektorCloud" && comp.PricingTier != "$29/seat/month" {
			t.Fatalf("expected VektorCloud pricingTier $29/seat/month, got %q", comp.PricingTier)
		}
	}

	// Every claim must remain traceable to valid captured evidence.
	if err := ValidateBriefTraceability(brief); err != nil {
		t.Fatalf("ValidateBriefTraceability failed: %v", err)
	}
}

func TestAnalyzePlainTextSourcesAndInvalidRecords(t *testing.T) {
	t.Parallel()

	raw := []CapturedSource{
		{
			ID:         "txt-1",
			URL:        "https://acme.example/pricing",
			CapturedAt: "2026-12-25",
			Competitor: "Acme",
			Text:       "Acme Pro costs $39/seat/month with annual billing. Enterprise SLA guarantees 99.95% uptime for regulated workloads.",
		},
		{
			ID:         "bad-url",
			URL:        "not-a-url",
			CapturedAt: "2026-12-25",
			Text:       "Missing scheme should be rejected.",
		},
		{
			ID:         "bad-date",
			URL:        "https://acme.example/about",
			CapturedAt: "invalid-date",
			Text:       "Invalid date should be rejected.",
		},
		{
			ID:         "empty-text",
			URL:        "https://acme.example/empty",
			CapturedAt: "2026-12-25",
			Text:       "   ",
		},
	}

	brief, err := AnalyzeSources(raw, DefaultAnalysisConfig(fixedAsOf()))
	if err != nil {
		t.Fatalf("AnalyzeSources failed: %v", err)
	}
	if brief.QualitySummary.Accepted != 1 || brief.QualitySummary.RejectedInvalid != 3 {
		t.Fatalf("unexpected quality summary: %+v", brief.QualitySummary)
	}
	if len(brief.Claims) < 2 {
		t.Fatalf("expected at least 2 plain-text extracted claims, got %+v", brief.Claims)
	}
}

func TestReviewerApprovalAndPublishGate(t *testing.T) {
	t.Parallel()

	raw, err := LoadCapturedSources("testdata/sources.json")
	if err != nil {
		t.Fatalf("LoadCapturedSources failed: %v", err)
	}
	brief, err := AnalyzeSources(raw, DefaultAnalysisConfig(fixedAsOf()))
	if err != nil {
		t.Fatalf("AnalyzeSources failed: %v", err)
	}

	if _, err := PublishBrief(brief, "markdown"); !errors.Is(err, ErrUnapprovedBrief) {
		t.Fatalf("expected ErrUnapprovedBrief before approval, got %v", err)
	}
	if err := ApproveBrief(&brief, "   ", "notes", fixedAsOf()); !errors.Is(err, ErrMissingReviewer) {
		t.Fatalf("expected ErrMissingReviewer for blank reviewer, got %v", err)
	}
	if err := ApproveBrief(&brief, "maria-reviewer", "Verified all citations", fixedAsOf()); err != nil {
		t.Fatalf("ApproveBrief failed: %v", err)
	}

	published, err := PublishBrief(brief, "json")
	if err != nil {
		t.Fatalf("PublishBrief failed after approval: %v", err)
	}

	var decoded MarketBrief
	if err := json.Unmarshal(published, &decoded); err != nil {
		t.Fatalf("decode published JSON failed: %v", err)
	}
	if decoded.Approval.Status != ApprovalApproved || decoded.Approval.Reviewer != "maria-reviewer" {
		t.Fatalf("unexpected approval record: %+v", decoded.Approval)
	}
}

func TestADKAgentBoundaryAndReferenceValidation(t *testing.T) {
	t.Parallel()

	raw, err := LoadCapturedSources("testdata/sources.json")
	if err != nil {
		t.Fatalf("LoadCapturedSources failed: %v", err)
	}
	cfg := DefaultAnalysisConfig(fixedAsOf())

	agentObj, tools, err := NewMarketAnalysisAgent(nil, raw, cfg)
	if err != nil {
		t.Fatalf("NewMarketAnalysisAgent failed: %v", err)
	}
	if agentObj.Name() != agentAppName {
		t.Fatalf("unexpected agent name: %q", agentObj.Name())
	}

	wantTools := map[string]bool{
		"list_captured_sources": true,
		"get_captured_source":   true,
		"build_market_brief":    true,
	}
	if len(tools) != len(wantTools) {
		t.Fatalf("expected exactly %d local tools, got %d", len(wantTools), len(tools))
	}
	for _, tl := range tools {
		name := tl.Name()
		if !wantTools[name] {
			t.Fatalf("unexpected or unsafe tool exposed to ADK agent: %q", name)
		}
		if strings.Contains(strings.ToLower(name), "browse") || strings.Contains(strings.ToLower(name), "fetch") || strings.Contains(strings.ToLower(name), "search") {
			t.Fatalf("browsing/search tool must not be exposed: %q", name)
		}
	}

	accepted, _, _, _ := NormalizeAndDeduplicate(raw, cfg)
	brief, err := AnalyzeSources(raw, cfg)
	if err != nil {
		t.Fatalf("AnalyzeSources failed: %v", err)
	}
	if err := ValidateADKBriefReferences(brief, accepted); err != nil {
		t.Fatalf("expected valid brief references, got %v", err)
	}

	// Inject an unsupplied source ID and ensure validator rejects it.
	tampered := brief
	tampered.Evidence = append([]Evidence{}, brief.Evidence...)
	tampered.Evidence[0].SourceID = "src-999-hallucinated"
	if err := ValidateADKBriefReferences(tampered, accepted); !errors.Is(err, ErrUntraceableClaim) {
		t.Fatalf("expected ErrUntraceableClaim for unsupplied source ID, got %v", err)
	}

	// Mismatched capture date must also be rejected.
	tamperedDate := brief
	tamperedDate.Evidence = append([]Evidence{}, brief.Evidence...)
	tamperedDate.Evidence[0].CapturedAt = "1999-01-01"
	if err := ValidateADKBriefReferences(tamperedDate, accepted); !errors.Is(err, ErrUntraceableClaim) {
		t.Fatalf("expected ErrUntraceableClaim for mismatched date, got %v", err)
	}
}

func TestRunADKSessionRequiresAPIKey(t *testing.T) {
	t.Setenv("GOOGLE_API_KEY", "")
	_, err := RunADKSession(context.Background(), "", nil, DefaultAnalysisConfig(fixedAsOf()))
	if !errors.Is(err, ErrMissingAPIKey) {
		t.Fatalf("expected ErrMissingAPIKey, got %v", err)
	}
}

func TestCLILocalApproveAndSafetyErrors(t *testing.T) {
	t.Setenv("GOOGLE_API_KEY", "")

	var stdout, stderr bytes.Buffer
	if err := runCLI(context.Background(), []string{
		"-mode=local",
		"-sources=testdata/sources.json",
		"-as-of=2026-12-29",
		"-format=markdown",
	}, &stdout, &stderr); err != nil {
		t.Fatalf("local markdown CLI failed: %v", err)
	}
	if !strings.Contains(stdout.String(), "Approval status:** `pending`") {
		t.Fatalf("expected pending approval status in output:\n%s", stdout.String())
	}

	// Remote URLs must be blocked.
	if err := runCLI(context.Background(), []string{
		"-sources=https://example.com/live.json",
	}, &bytes.Buffer{}, &bytes.Buffer{}); !errors.Is(err, adapters.ErrRemoteCaptureDisallowed) {
		t.Fatalf("expected ErrRemoteCaptureDisallowed, got %v", err)
	}

	// Approving without a reviewer must fail.
	if err := runCLI(context.Background(), []string{
		"-approve",
		"-as-of=2026-12-29",
	}, &bytes.Buffer{}, &bytes.Buffer{}); !errors.Is(err, ErrMissingReviewer) {
		t.Fatalf("expected ErrMissingReviewer, got %v", err)
	}

	// Approving with a reviewer writes valid JSON output file.
	outPath := filepath.Join(t.TempDir(), "brief.json")
	if err := runCLI(context.Background(), []string{
		"-mode=local",
		"-sources=testdata/sources.json",
		"-as-of=2026-12-29",
		"-format=json",
		"-approve",
		"-reviewer=qa-lead",
		"-notes=ready for distribution",
		"-out=" + outPath,
	}, &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
		t.Fatalf("approved CLI write failed: %v", err)
	}

	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read output file failed: %v", err)
	}
	var decoded MarketBrief
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("decode output JSON failed: %v", err)
	}
	if decoded.Approval.Status != ApprovalApproved || decoded.Approval.Reviewer != "qa-lead" {
		t.Fatalf("unexpected CLI approval record: %+v", decoded.Approval)
	}

	// Explicit adk mode without GOOGLE_API_KEY must fail honestly.
	if err := runCLI(context.Background(), []string{
		"-mode=adk",
		"-sources=testdata/sources.json",
	}, &bytes.Buffer{}, &bytes.Buffer{}); !errors.Is(err, ErrMissingAPIKey) {
		t.Fatalf("expected ErrMissingAPIKey in adk mode, got %v", err)
	}
}
