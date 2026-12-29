package adapters

import (
	"errors"
	"strings"
	"testing"
)

func TestLoadLocalSourceFileRejectsRemoteURLs(t *testing.T) {
	t.Parallel()

	cases := []string{
		"https://example.com/sources.json",
		"http://example.com/sources.json",
		"ftp://example.com/sources.json",
	}
	for _, tc := range cases {
		if _, err := LoadLocalSourceFile(tc); !errors.Is(err, ErrRemoteCaptureDisallowed) {
			t.Fatalf("LoadLocalSourceFile(%q): expected ErrRemoteCaptureDisallowed, got %v", tc, err)
		}
	}
	if _, err := LoadLocalSourceFile("   "); !errors.Is(err, ErrEmptyCapturePath) {
		t.Fatalf("expected ErrEmptyCapturePath, got %v", err)
	}
}

func TestNormalizeURLCanonicalizesTrackingAndTrailingSlash(t *testing.T) {
	t.Parallel()

	got1, err := NormalizeURL("HTTPS://NordicGrid.Example/pricing/?utm_source=news&b=2&fbclid=xyz&a=1#plans")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got2, err := NormalizeURL("https://nordicgrid.example/pricing?a=1&b=2")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got1 != got2 {
		t.Fatalf("expected identical canonical URLs:\n  got1=%s\n  got2=%s", got1, got2)
	}
}

func TestScanConfidentialRedactsSecretValues(t *testing.T) {
	t.Parallel()

	secret := "AIzaSyDummySecretTokenValue1234567890"
	finding := ScanConfidential(false, "[INTERNAL] pricing memo with "+secret)
	if !finding.Detected {
		t.Fatal("expected confidential finding to be detected")
	}
	joined := strings.Join(finding.Reasons, " ")
	if strings.Contains(joined, secret) {
		t.Fatalf("confidential reasons leaked secret value: %s", joined)
	}
}

func TestParseCapturedAt(t *testing.T) {
	t.Parallel()

	if _, err := ParseCapturedAt("2026-12-20"); err != nil {
		t.Fatalf("expected YYYY-MM-DD to parse, got %v", err)
	}
	if _, err := ParseCapturedAt("2026-12-20T14:30:00Z"); err != nil {
		t.Fatalf("expected RFC3339 to parse, got %v", err)
	}
	if _, err := ParseCapturedAt("20/12/2026"); err == nil {
		t.Fatal("expected invalid date format to fail")
	}
}

func TestScoreSourceQualityAndFreshness(t *testing.T) {
	t.Parallel()

	fresh := ScoreSourceQuality("pricing_page", "NordicGrid", strings.Repeat("a", 80), false)
	stale := ScoreSourceQuality("pricing_page", "NordicGrid", strings.Repeat("a", 80), true)
	rumor := ScoreSourceQuality("community_post", "", "short rumor", false)

	if fresh.Score <= stale.Score {
		t.Fatalf("expected fresh score (%d) > stale score (%d)", fresh.Score, stale.Score)
	}
	if fresh.Tier != "high" {
		t.Fatalf("expected high tier for fresh vendor doc, got %q", fresh.Tier)
	}
	if rumor.Tier != "low" {
		t.Fatalf("expected low tier for unverified short rumor, got %q", rumor.Tier)
	}
}

func TestClassifyTaxonomyAndUnsupportedLanguage(t *testing.T) {
	t.Parallel()

	tax := ClassifyTaxonomy("Cloud observability platform offers SOC 2 encryption, 99.99% SLA, and $49/seat pricing APIs.")
	if tax.Domain != "cloud_infrastructure_and_ops" {
		t.Fatalf("unexpected domain: %q", tax.Domain)
	}
	for _, want := range []string{"capabilities", "pricing", "security", "sla"} {
		found := false
		for _, got := range tax.Categories {
			if got == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected category %q in %v", want, tax.Categories)
		}
	}

	if !IsUnsupportedLanguage("Competitor is rumored to cut enterprise pricing next quarter.") {
		t.Fatal("expected rumored statement to be flagged unsupported")
	}
	if IsUnsupportedLanguage("Enterprise SLA guarantees 99.99% uptime.") {
		t.Fatal("expected factual SLA statement not to be flagged unsupported")
	}
}

func TestRenderMarkdownAndJSON(t *testing.T) {
	t.Parallel()

	brief := ReportBrief{
		Title:          "Test Brief",
		AsOf:           "2026-12-29",
		ApprovalStatus: "approved",
		Reviewer:       "alice",
		ReviewedAt:     "2026-12-29T10:00:00Z",
		Disclaimer:     "Local sources only.",
		Domain:         "b2b_software",
		Segments:       []string{"enterprise"},
		Categories:     []string{"pricing"},
		TotalInput:     2,
		Accepted:       1,
		Stale:          1,
		AvgQuality:     75.0,
		StaleSources: []ReportStaleSource{
			{ID: "src-1", URL: "https://example.com", CapturedAt: "2026-01-01", AgeDays: 362, MaxAgeDays: 90},
		},
	}

	md := RenderMarkdown(brief)
	for _, needle := range []string{"# Test Brief", "approved", "alice", "Stale Sources", "src-1"} {
		if !strings.Contains(md, needle) {
			t.Fatalf("expected markdown to contain %q:\n%s", needle, md)
		}
	}

	js, err := RenderJSON(brief)
	if err != nil {
		t.Fatalf("RenderJSON error: %v", err)
	}
	if !strings.Contains(string(js), `"Title": "Test Brief"`) {
		t.Fatalf("unexpected JSON output:\n%s", string(js))
	}
}
