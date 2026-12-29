package adapters

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ReportBrief is the transport DTO accepted by report renderers so adapters do not import package main.
type ReportBrief struct {
	Title           string
	AsOf            string
	ApprovalStatus  string
	Reviewer        string
	ReviewedAt      string
	Disclaimer      string
	Domain          string
	Segments        []string
	Categories      []string
	TotalInput      int
	Accepted        int
	Deduplicated    int
	Stale           int
	RejectedConf    int
	RejectedInvalid int
	AvgQuality      float64
	Competitors     []ReportCompetitor
	Claims          []ReportClaim
	Evidence        []ReportEvidence
	Gaps            []ReportGap
	StaleSources    []ReportStaleSource
	RejectedSources []ReportRejectedSource
}

// ReportCompetitor represents a competitor row in rendered output.
type ReportCompetitor struct {
	Name            string
	Segment         string
	PricingTier     string
	KeyCapabilities []string
	SourceIDs       []string
	ClaimCount      int
	MissingFields   []string
}

// ReportClaim represents a deduplicated claim row in rendered output.
type ReportClaim struct {
	ID               string
	Competitor       string
	Category         string
	Statement        string
	Confidence       string
	Status           string
	SourceIDs        []string
	LatestCapturedAt string
	DuplicateCount   int
}

// ReportEvidence represents a captured evidence citation in rendered output.
type ReportEvidence struct {
	ID           string
	SourceID     string
	URL          string
	CapturedAt   string
	Excerpt      string
	SourceType   string
	QualityScore int
	Stale        bool
}

// ReportGap represents an explicit evidence gap or risk item in rendered output.
type ReportGap struct {
	ID             string
	Kind           string
	Severity       string
	Competitor     string
	Description    string
	SourceIDs      []string
	Recommendation string
}

// ReportStaleSource represents a stale source warning row.
type ReportStaleSource struct {
	ID         string
	URL        string
	CapturedAt string
	AgeDays    int
	MaxAgeDays int
}

// ReportRejectedSource represents a quarantined or invalid source row.
type ReportRejectedSource struct {
	ID         string
	URL        string
	CapturedAt string
	Reason     string
}

// RenderJSON formats any structured brief payload as indented JSON.
func RenderJSON(v any) ([]byte, error) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal market brief json: %w", err)
	}
	return append(data, '\n'), nil
}

// RenderMarkdown renders a concise, auditable Markdown market brief.
func RenderMarkdown(b ReportBrief) string {
	var sb strings.Builder

	fmt.Fprintf(&sb, "# %s\n\n", b.Title)
	fmt.Fprintf(&sb, "- **As of:** `%s`\n", b.AsOf)
	fmt.Fprintf(&sb, "- **Approval status:** `%s`", b.ApprovalStatus)
	if b.Reviewer != "" {
		fmt.Fprintf(&sb, " (reviewer: `%s`, reviewed at: `%s`)", b.Reviewer, b.ReviewedAt)
	}
	sb.WriteString("\n")
	fmt.Fprintf(&sb, "- **Taxonomy:** domain `%s` | segments: %s | categories: %s\n",
		b.Domain, joinOrDash(b.Segments), joinOrDash(b.Categories))
	fmt.Fprintf(&sb, "- **Quality summary:** input=%d, accepted=%d, deduplicated=%d, stale=%d, confidential_rejected=%d, invalid_rejected=%d, avg_quality=%.1f\n\n",
		b.TotalInput, b.Accepted, b.Deduplicated, b.Stale, b.RejectedConf, b.RejectedInvalid, b.AvgQuality)
	fmt.Fprintf(&sb, "> %s\n\n", b.Disclaimer)

	sb.WriteString("## Competitors\n\n")
	if len(b.Competitors) == 0 {
		sb.WriteString("_No competitors extracted._\n\n")
	} else {
		sb.WriteString("| Competitor | Segment | Pricing | Claims | Sources | Missing Fields |\n")
		sb.WriteString("| --- | --- | --- | ---: | --- | --- |\n")
		for _, c := range b.Competitors {
			fmt.Fprintf(&sb, "| %s | %s | %s | %d | %s | %s |\n",
				escapePipe(c.Name),
				escapePipe(valueOrDash(c.Segment)),
				escapePipe(valueOrDash(c.PricingTier)),
				c.ClaimCount,
				escapePipe(joinOrDash(c.SourceIDs)),
				escapePipe(joinOrDash(c.MissingFields)),
			)
		}
		sb.WriteString("\n")
	}

	sb.WriteString("## Verified & Deduplicated Claims\n\n")
	if len(b.Claims) == 0 {
		sb.WriteString("_No verified claims._\n\n")
	} else {
		for _, cl := range b.Claims {
			fmt.Fprintf(&sb, "- **%s** [%s | %s | confidence: `%s` | latest: `%s` | sources: %s",
				cl.ID, cl.Competitor, cl.Category, cl.Confidence, cl.LatestCapturedAt, strings.Join(cl.SourceIDs, ", "))
			if cl.DuplicateCount > 0 {
				fmt.Fprintf(&sb, " | merged duplicates: %d", cl.DuplicateCount)
			}
			fmt.Fprintf(&sb, "]: %s\n", cl.Statement)
		}
		sb.WriteString("\n")
	}

	sb.WriteString("## Evidence Gaps & Risks\n\n")
	if len(b.Gaps) == 0 {
		sb.WriteString("_No evidence gaps detected._\n\n")
	} else {
		for _, g := range b.Gaps {
			target := g.Competitor
			if target == "" {
				target = "market-wide"
			}
			fmt.Fprintf(&sb, "- **%s** (`%s` / `%s` — %s): %s _Recommendation: %s_\n",
				g.ID, g.Kind, g.Severity, target, g.Description, g.Recommendation)
		}
		sb.WriteString("\n")
	}

	if len(b.StaleSources) > 0 {
		sb.WriteString("## Stale Sources\n\n")
		for _, s := range b.StaleSources {
			fmt.Fprintf(&sb, "- **%s** (`%s`, age: %d days > max %d days): %s\n",
				s.ID, s.CapturedAt, s.AgeDays, s.MaxAgeDays, s.URL)
		}
		sb.WriteString("\n")
	}

	if len(b.RejectedSources) > 0 {
		sb.WriteString("## Quarantined / Rejected Sources\n\n")
		for _, r := range b.RejectedSources {
			fmt.Fprintf(&sb, "- **%s** (%s): %s\n", r.ID, r.Reason, r.URL)
		}
		sb.WriteString("\n")
	}

	sb.WriteString("## Evidence Register\n\n")
	if len(b.Evidence) == 0 {
		sb.WriteString("_No evidence recorded._\n")
	} else {
		for _, e := range b.Evidence {
			staleTag := ""
			if e.Stale {
				staleTag = " [STALE]"
			}
			fmt.Fprintf(&sb, "- **%s** → `%s` (`%s`, `%s`, quality=%d)%s: %s — \"%s\"\n",
				e.ID, e.SourceID, e.CapturedAt, e.SourceType, e.QualityScore, staleTag, e.URL, e.Excerpt)
		}
	}

	return sb.String()
}

func joinOrDash(items []string) string {
	if len(items) == 0 {
		return "—"
	}
	return strings.Join(items, ", ")
}

func valueOrDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}

func escapePipe(s string) string {
	return strings.ReplaceAll(s, "|", "\\|")
}
