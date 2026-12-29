package main

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/GhandyP/76-competition-market-analysis/adapters"
)

var (
	sentenceSplitRE = regexp.MustCompile(`[.!?]+`)
	priceCueRE      = regexp.MustCompile(`(?i)(\$\s?\d[\d,]*(?:\.\d+)?(?:\s?/\s?(?:seat|user)(?:\s?/\s?(?:month|mo|year|yr))?|\s?/\s?(?:month|mo|year|yr))?|free tier|custom enterprise pricing)`)
)

// LoadCapturedSources reads and decodes a local JSON source fixture.
// Remote URLs are rejected inside adapters.LoadLocalSourceFile to prevent browsing.
func LoadCapturedSources(path string) ([]CapturedSource, error) {
	data, err := adapters.LoadLocalSourceFile(path)
	if err != nil {
		return nil, err
	}
	return ParseCapturedSources(data)
}

// ParseCapturedSources decodes either a JSON array of CapturedSource or an object with a "sources" array.
func ParseCapturedSources(data []byte) ([]CapturedSource, error) {
	var sources []CapturedSource
	if err := json.Unmarshal(data, &sources); err == nil {
		return sources, nil
	}

	var envelope struct {
		Sources []CapturedSource `json:"sources"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return nil, fmt.Errorf("%w: decode captured sources JSON: %v", ErrInvalidSource, err)
	}
	return envelope.Sources, nil
}

// NormalizeAndDeduplicate validates, screens for confidential data, classifies, scores,
// and deduplicates a raw CapturedSource slice.
func NormalizeAndDeduplicate(raw []CapturedSource, cfg AnalysisConfig) ([]NormalizedSource, []RejectedSource, []StaleSource, SourceQualitySummary) {
	if cfg.AsOf.IsZero() {
		cfg.AsOf = time.Now().UTC()
	}
	if cfg.MaxAgeDays <= 0 {
		cfg.MaxAgeDays = DefaultMaxAgeDays
	}

	summary := SourceQualitySummary{TotalInput: len(raw)}
	accepted := make([]NormalizedSource, 0, len(raw))
	rejected := make([]RejectedSource, 0)
	staleSources := make([]StaleSource, 0)

	seenByURL := make(map[string]struct{})
	seenByHash := make(map[string]struct{})
	qualityTotal := 0

	for idx, src := range raw {
		id := strings.TrimSpace(src.ID)
		if id == "" {
			id = fmt.Sprintf("src-%03d", idx+1)
		}

		// 1. Validate URL and text first.
		canonURL, urlErr := adapters.NormalizeURL(src.URL)
		if urlErr != nil {
			summary.RejectedInvalid++
			rejected = append(rejected, RejectedSource{
				ID:         id,
				URL:        src.URL,
				CapturedAt: src.CapturedAt,
				Reason:     fmt.Sprintf("%s: %v", ErrInvalidSource.Error(), urlErr),
			})
			continue
		}

		normText := adapters.NormalizeText(src.Text)
		if normText == "" {
			summary.RejectedInvalid++
			rejected = append(rejected, RejectedSource{
				ID:         id,
				URL:        canonURL,
				CapturedAt: src.CapturedAt,
				Reason:     fmt.Sprintf("%s: text is empty", ErrInvalidSource.Error()),
			})
			continue
		}

		capturedAt, timeErr := adapters.ParseCapturedAt(src.CapturedAt)
		if timeErr != nil {
			summary.RejectedInvalid++
			rejected = append(rejected, RejectedSource{
				ID:         id,
				URL:        canonURL,
				CapturedAt: src.CapturedAt,
				Reason:     fmt.Sprintf("%s: %v", ErrInvalidSource.Error(), timeErr),
			})
			continue
		}

		// 2. Screen for confidential internal data or secrets BEFORE storing/exposing text.
		finding := adapters.ScanConfidential(src.Confidential, normText)
		if finding.Detected {
			summary.RejectedConfidential++
			rejected = append(rejected, RejectedSource{
				ID:         id,
				URL:        canonURL,
				CapturedAt: capturedAt.Format("2006-01-02"),
				Reason:     fmt.Sprintf("%s (%s)", ErrConfidentialSource.Error(), strings.Join(finding.Reasons, "; ")),
			})
			continue
		}

		// 3. Deduplicate by canonical URL or normalized content hash.
		hash := adapters.ContentHash(normText)
		if _, exists := seenByURL[canonURL]; exists {
			summary.Deduplicated++
			continue
		}
		if _, exists := seenByHash[hash]; exists {
			summary.Deduplicated++
			continue
		}
		seenByURL[canonURL] = struct{}{}
		seenByHash[hash] = struct{}{}

		// 4. Score staleness, quality, and taxonomy.
		ageDays := int(cfg.AsOf.UTC().Sub(capturedAt).Hours() / 24)
		if ageDays < 0 {
			ageDays = 0
		}
		isStale := ageDays > cfg.MaxAgeDays

		sourceType := adapters.InferSourceType(src.SourceType, canonURL)
		quality := adapters.ScoreSourceQuality(sourceType, src.Publisher, normText, isStale)
		tax := adapters.ClassifyTaxonomy(normText, src.Tags...)

		ns := NormalizedSource{
			ID:               id,
			URL:              strings.TrimSpace(src.URL),
			CanonicalURL:     canonURL,
			ContentHash:      hash,
			CapturedAt:       capturedAt,
			Text:             normText,
			Publisher:        strings.TrimSpace(src.Publisher),
			SourceType:       sourceType,
			Competitor:       strings.TrimSpace(src.Competitor),
			Tags:             src.Tags,
			QualityScore:     quality.Score,
			QualityTier:      quality.Tier,
			AgeDays:          ageDays,
			Stale:            isStale,
			Categories:       tax.Categories,
			Segments:         tax.Segments,
			StructuredClaims: src.StructuredClaims,
		}
		accepted = append(accepted, ns)
		qualityTotal += ns.QualityScore

		if isStale {
			summary.Stale++
			staleSources = append(staleSources, StaleSource{
				ID:         ns.ID,
				URL:        ns.CanonicalURL,
				CapturedAt: ns.CapturedAt.Format("2006-01-02"),
				AgeDays:    ageDays,
				MaxAgeDays: cfg.MaxAgeDays,
			})
		}
	}

	sort.Slice(accepted, func(i, j int) bool {
		return accepted[i].ID < accepted[j].ID
	})
	sort.Slice(staleSources, func(i, j int) bool {
		return staleSources[i].ID < staleSources[j].ID
	})
	sort.Slice(rejected, func(i, j int) bool {
		return rejected[i].ID < rejected[j].ID
	})

	summary.Accepted = len(accepted)
	if summary.Accepted > 0 {
		summary.AverageQualityScore = math.Round((float64(qualityTotal)/float64(summary.Accepted))*10) / 10
	}

	return accepted, rejected, staleSources, summary
}

// AnalyzeSources synthesizes captured sources into a traceable, dated, reviewer-gated MarketBrief.
func AnalyzeSources(raw []CapturedSource, cfg AnalysisConfig) (MarketBrief, error) {
	if cfg.Title == "" {
		cfg.Title = DefaultBriefTitle
	}
	if cfg.AsOf.IsZero() {
		cfg.AsOf = time.Now().UTC()
	}
	if cfg.MaxAgeDays <= 0 {
		cfg.MaxAgeDays = DefaultMaxAgeDays
	}
	if len(cfg.ExpectedCompetitorFields) == 0 {
		cfg.ExpectedCompetitorFields = []string{"pricing", "sla", "security"}
	}

	sources, rejected, staleSources, summary := NormalizeAndDeduplicate(raw, cfg)

	evidenceBySource := make(map[string]Evidence, len(sources))
	evidenceList := make([]Evidence, 0, len(sources))
	for i, s := range sources {
		ev := Evidence{
			ID:           fmt.Sprintf("ev-%03d", i+1),
			SourceID:     s.ID,
			URL:          s.CanonicalURL,
			CapturedAt:   s.CapturedAt.Format("2006-01-02"),
			Excerpt:      truncateExcerpt(s.Text, 180),
			Publisher:    s.Publisher,
			SourceType:   s.SourceType,
			QualityScore: s.QualityScore,
			Stale:        s.Stale,
		}
		evidenceBySource[s.ID] = ev
		evidenceList = append(evidenceList, ev)
	}

	claimsByKey := make(map[string]*Claim)
	claimOrder := make([]string, 0)
	gaps := make([]Gap, 0)
	gapSeq := 1
	addGap := func(kind, severity, competitor, desc string, sourceIDs []string, rec string) {
		gaps = append(gaps, Gap{
			ID:             fmt.Sprintf("gap-%03d", gapSeq),
			Kind:           kind,
			Severity:       severity,
			Competitor:     competitor,
			Description:    desc,
			SourceIDs:      dedupeSorted(sourceIDs),
			Recommendation: rec,
		})
		gapSeq++
	}

	segmentSet := make(map[string]struct{})
	categorySet := make(map[string]struct{})
	domain := "b2b_software"

	competitorCategories := make(map[string]map[string]struct{})
	competitorSources := make(map[string]map[string]struct{})
	competitorSegments := make(map[string]map[string]struct{})
	competitorPricing := make(map[string]string)
	competitorCaps := make(map[string][]string)

	for _, s := range sources {
		tax := adapters.ClassifyTaxonomy(s.Text, s.Tags...)
		if tax.Domain != "b2b_software" {
			domain = tax.Domain
		}
		for _, seg := range tax.Segments {
			segmentSet[seg] = struct{}{}
		}
		for _, cat := range tax.Categories {
			categorySet[cat] = struct{}{}
		}

		ev := evidenceBySource[s.ID]
		candidates := extractCandidates(s)

		for _, cand := range candidates {
			comp := strings.TrimSpace(cand.Competitor)
			if comp == "" {
				comp = strings.TrimSpace(s.Competitor)
			}
			if comp == "" {
				comp = "Market"
			}

			stmt := adapters.NormalizeText(cand.Statement)
			if stmt == "" {
				continue
			}

			cat := strings.ToLower(strings.TrimSpace(cand.Category))
			if cat == "" {
				cat = adapters.ClassifyTaxonomy(stmt).Categories[0]
			}
			categorySet[cat] = struct{}{}

			// Flag unsupported or speculative conclusions instead of promoting them as verified facts.
			explicitUnsupported := cand.Supported != nil && !*cand.Supported
			if explicitUnsupported || adapters.IsUnsupportedLanguage(stmt) {
				addGap(
					"unsupported_conclusion",
					"high",
					comp,
					fmt.Sprintf("Excluded unverified or speculative claim from %s: %q", s.ID, stmt),
					[]string{s.ID},
					"Obtain primary vendor documentation or verified filing before citing this claim.",
				)
				continue
			}

			key := adapters.CanonicalKey(comp, cat, stmt)
			if existing, ok := claimsByKey[key]; ok {
				if !contains(existing.SourceIDs, s.ID) {
					existing.SourceIDs = append(existing.SourceIDs, s.ID)
					existing.EvidenceIDs = append(existing.EvidenceIDs, ev.ID)
					existing.DuplicateCount++
				}
				if ev.CapturedAt > existing.LatestCapturedAt {
					existing.LatestCapturedAt = ev.CapturedAt
				}
				if existing.Status == "stale" && !s.Stale {
					existing.Status = "verified"
					existing.Confidence = confidenceFromScore(s.QualityScore, false)
				}
			} else {
				status := "verified"
				if s.Stale {
					status = "stale"
				}
				claimsByKey[key] = &Claim{
					ID:               fmt.Sprintf("clm-%03d", len(claimOrder)+1),
					Competitor:       comp,
					Category:         cat,
					Statement:        stmt,
					NormalizedKey:    key,
					Confidence:       confidenceFromScore(s.QualityScore, s.Stale),
					Status:           status,
					EvidenceIDs:      []string{ev.ID},
					SourceIDs:        []string{s.ID},
					LatestCapturedAt: ev.CapturedAt,
					DuplicateCount:   0,
				}
				claimOrder = append(claimOrder, key)
			}

			if !strings.EqualFold(comp, "Market") {
				if competitorCategories[comp] == nil {
					competitorCategories[comp] = make(map[string]struct{})
				}
				competitorCategories[comp][cat] = struct{}{}

				if competitorSources[comp] == nil {
					competitorSources[comp] = make(map[string]struct{})
				}
				competitorSources[comp][s.ID] = struct{}{}

				if competitorSegments[comp] == nil {
					competitorSegments[comp] = make(map[string]struct{})
				}
				for _, seg := range s.Segments {
					if seg != "unspecified" {
						competitorSegments[comp][seg] = struct{}{}
					}
				}

				if cat == "pricing" && competitorPricing[comp] == "" {
					if match := priceCueRE.FindString(stmt); match != "" {
						competitorPricing[comp] = match
					} else {
						competitorPricing[comp] = truncateExcerpt(stmt, 60)
					}
				}
				if cat == "capabilities" || cat == "security" || cat == "sla" {
					competitorCaps[comp] = appendUnique(competitorCaps[comp], truncateExcerpt(stmt, 80))
				}
			}
		}
	}

	claims := make([]Claim, 0, len(claimOrder))
	for _, key := range claimOrder {
		c := claimsByKey[key]
		sort.Strings(c.SourceIDs)
		sort.Strings(c.EvidenceIDs)
		claims = append(claims, *c)
	}

	// Build competitor summaries and surface missing coverage gaps.
	compNames := make([]string, 0, len(competitorSources))
	for name := range competitorSources {
		compNames = append(compNames, name)
	}
	sort.Strings(compNames)

	competitors := make([]Competitor, 0, len(compNames))
	for _, name := range compNames {
		srcIDs := keysSorted(competitorSources[name])
		segs := keysSorted(competitorSegments[name])
		claimCount := 0
		for _, cl := range claims {
			if cl.Competitor == name {
				claimCount++
			}
		}

		var missing []string
		for _, expected := range cfg.ExpectedCompetitorFields {
			if _, ok := competitorCategories[name][expected]; !ok {
				missing = append(missing, expected)
			}
		}
		sort.Strings(missing)

		if len(missing) > 0 {
			addGap(
				"missing_evidence",
				"medium",
				name,
				fmt.Sprintf("No captured evidence covering: %s.", strings.Join(missing, ", ")),
				srcIDs,
				fmt.Sprintf("Capture fresh primary documentation for %s (%s).", name, strings.Join(missing, ", ")),
			)
		}

		segment := ""
		if len(segs) > 0 {
			segment = strings.Join(segs, ", ")
		}
		competitors = append(competitors, Competitor{
			Name:            name,
			Segment:         segment,
			PricingTier:     competitorPricing[name],
			KeyCapabilities: competitorCaps[name],
			SourceIDs:       srcIDs,
			ClaimCount:      claimCount,
			MissingFields:   missing,
		})
	}

	// Explicit gaps for stale and rejected confidential/invalid sources.
	for _, stale := range staleSources {
		addGap(
			"stale_source",
			"medium",
			"",
			fmt.Sprintf("Source %s captured on %s is %d days old (threshold: %d days).", stale.ID, stale.CapturedAt, stale.AgeDays, stale.MaxAgeDays),
			[]string{stale.ID},
			"Recapture an up-to-date snapshot before citing in an external brief.",
		)
	}
	for _, rej := range rejected {
		if strings.Contains(rej.Reason, ErrConfidentialSource.Error()) {
			addGap(
				"confidential_data_blocked",
				"high",
				"",
				fmt.Sprintf("Source %s was quarantined and excluded from synthesis: %s.", rej.ID, rej.Reason),
				[]string{rej.ID},
				"Use only approved public or sanitized sources; never distribute confidential internal records.",
			)
		}
	}

	brief := MarketBrief{
		Title:           cfg.Title,
		AsOf:            cfg.AsOf.UTC().Format("2006-01-02"),
		Competitors:     competitors,
		Claims:          claims,
		Evidence:        evidenceList,
		Gaps:            gaps,
		StaleSources:    staleSources,
		RejectedSources: rejected,
		QualitySummary:  summary,
		Taxonomy: MarketTaxonomy{
			Domain:     domain,
			Segments:   keysSorted(segmentSet),
			Categories: keysSorted(categorySet),
		},
		Approval: ApprovalRecord{
			Status: ApprovalPending,
		},
		Disclaimer: DefaultDisclaimer,
	}

	if err := ValidateBriefTraceability(brief); err != nil {
		return MarketBrief{}, err
	}
	return brief, nil
}

// ValidateBriefTraceability enforces that every claim links to at least one captured evidence item
// with a valid source ID and capture date.
func ValidateBriefTraceability(brief MarketBrief) error {
	evMap := make(map[string]Evidence, len(brief.Evidence))
	for _, e := range brief.Evidence {
		if strings.TrimSpace(e.SourceID) == "" || strings.TrimSpace(e.CapturedAt) == "" {
			return fmt.Errorf("%w: evidence %s missing sourceId or capturedAt", ErrUntraceableClaim, e.ID)
		}
		evMap[e.ID] = e
	}

	for _, c := range brief.Claims {
		if len(c.EvidenceIDs) == 0 || len(c.SourceIDs) == 0 {
			return fmt.Errorf("%w: claim %s has no linked evidence", ErrUntraceableClaim, c.ID)
		}
		if strings.TrimSpace(c.LatestCapturedAt) == "" {
			return fmt.Errorf("%w: claim %s has no capture date", ErrUntraceableClaim, c.ID)
		}
		for _, evID := range c.EvidenceIDs {
			ev, ok := evMap[evID]
			if !ok {
				return fmt.Errorf("%w: claim %s references unknown evidence %s", ErrUntraceableClaim, c.ID, evID)
			}
			if !contains(c.SourceIDs, ev.SourceID) {
				return fmt.Errorf("%w: claim %s evidence %s source %s mismatch", ErrUntraceableClaim, c.ID, evID, ev.SourceID)
			}
		}
	}
	return nil
}

// ApproveBrief records reviewer approval required before distribution.
func ApproveBrief(brief *MarketBrief, reviewer, notes string, reviewedAt time.Time) error {
	rev := strings.TrimSpace(reviewer)
	if rev == "" {
		return ErrMissingReviewer
	}
	if reviewedAt.IsZero() {
		reviewedAt = time.Now().UTC()
	}
	if err := ValidateBriefTraceability(*brief); err != nil {
		return err
	}
	brief.Approval = ApprovalRecord{
		Status:     ApprovalApproved,
		Reviewer:   rev,
		ReviewedAt: reviewedAt.UTC().Format(time.RFC3339),
		Notes:      strings.TrimSpace(notes),
	}
	return nil
}

// PublishBrief renders a brief for distribution only if it is dated, traceable, and reviewer-approved.
func PublishBrief(brief MarketBrief, format string) ([]byte, error) {
	if brief.Approval.Status != ApprovalApproved || strings.TrimSpace(brief.Approval.Reviewer) == "" || strings.TrimSpace(brief.Approval.ReviewedAt) == "" {
		return nil, ErrUnapprovedBrief
	}
	if strings.TrimSpace(brief.AsOf) == "" {
		return nil, fmt.Errorf("%w: brief missing asOf date", ErrInvalidSource)
	}
	if err := ValidateBriefTraceability(brief); err != nil {
		return nil, err
	}
	return RenderBrief(brief, format)
}

// RenderBrief renders a brief in either "json" or "markdown" format.
func RenderBrief(brief MarketBrief, format string) ([]byte, error) {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", "markdown", "md":
		return []byte(adapters.RenderMarkdown(toReportBrief(brief))), nil
	case "json":
		return adapters.RenderJSON(brief)
	default:
		return nil, fmt.Errorf("unsupported format %q (expected markdown or json)", format)
	}
}

func extractCandidates(s NormalizedSource) []ClaimCandidate {
	if len(s.StructuredClaims) > 0 {
		return s.StructuredClaims
	}

	parts := sentenceSplitRE.Split(s.Text, -1)
	out := make([]ClaimCandidate, 0, len(parts))
	for _, raw := range parts {
		stmt := adapters.NormalizeText(raw)
		if len(stmt) < 20 {
			continue
		}
		cat := adapters.ClassifyTaxonomy(stmt).Categories[0]
		out = append(out, ClaimCandidate{
			Competitor: s.Competitor,
			Category:   cat,
			Statement:  stmt,
			Excerpt:    stmt,
		})
	}
	return out
}

func confidenceFromScore(score int, stale bool) string {
	if stale {
		return "low"
	}
	switch {
	case score >= 80:
		return "high"
	case score >= 55:
		return "medium"
	default:
		return "low"
	}
}

func truncateExcerpt(s string, maxLen int) string {
	clean := adapters.NormalizeText(s)
	if len(clean) <= maxLen {
		return clean
	}
	return strings.TrimSpace(clean[:maxLen-3]) + "..."
}

func toReportBrief(b MarketBrief) adapters.ReportBrief {
	rb := adapters.ReportBrief{
		Title:           b.Title,
		AsOf:            b.AsOf,
		ApprovalStatus:  string(b.Approval.Status),
		Reviewer:        b.Approval.Reviewer,
		ReviewedAt:      b.Approval.ReviewedAt,
		Disclaimer:      b.Disclaimer,
		Domain:          b.Taxonomy.Domain,
		Segments:        b.Taxonomy.Segments,
		Categories:      b.Taxonomy.Categories,
		TotalInput:      b.QualitySummary.TotalInput,
		Accepted:        b.QualitySummary.Accepted,
		Deduplicated:    b.QualitySummary.Deduplicated,
		Stale:           b.QualitySummary.Stale,
		RejectedConf:    b.QualitySummary.RejectedConfidential,
		RejectedInvalid: b.QualitySummary.RejectedInvalid,
		AvgQuality:      b.QualitySummary.AverageQualityScore,
	}
	for _, c := range b.Competitors {
		rb.Competitors = append(rb.Competitors, adapters.ReportCompetitor{
			Name:            c.Name,
			Segment:         c.Segment,
			PricingTier:     c.PricingTier,
			KeyCapabilities: c.KeyCapabilities,
			SourceIDs:       c.SourceIDs,
			ClaimCount:      c.ClaimCount,
			MissingFields:   c.MissingFields,
		})
	}
	for _, cl := range b.Claims {
		rb.Claims = append(rb.Claims, adapters.ReportClaim{
			ID:               cl.ID,
			Competitor:       cl.Competitor,
			Category:         cl.Category,
			Statement:        cl.Statement,
			Confidence:       cl.Confidence,
			Status:           cl.Status,
			SourceIDs:        cl.SourceIDs,
			LatestCapturedAt: cl.LatestCapturedAt,
			DuplicateCount:   cl.DuplicateCount,
		})
	}
	for _, e := range b.Evidence {
		rb.Evidence = append(rb.Evidence, adapters.ReportEvidence{
			ID:           e.ID,
			SourceID:     e.SourceID,
			URL:          e.URL,
			CapturedAt:   e.CapturedAt,
			Excerpt:      e.Excerpt,
			SourceType:   e.SourceType,
			QualityScore: e.QualityScore,
			Stale:        e.Stale,
		})
	}
	for _, g := range b.Gaps {
		rb.Gaps = append(rb.Gaps, adapters.ReportGap{
			ID:             g.ID,
			Kind:           g.Kind,
			Severity:       g.Severity,
			Competitor:     g.Competitor,
			Description:    g.Description,
			SourceIDs:      g.SourceIDs,
			Recommendation: g.Recommendation,
		})
	}
	for _, s := range b.StaleSources {
		rb.StaleSources = append(rb.StaleSources, adapters.ReportStaleSource{
			ID:         s.ID,
			URL:        s.URL,
			CapturedAt: s.CapturedAt,
			AgeDays:    s.AgeDays,
			MaxAgeDays: s.MaxAgeDays,
		})
	}
	for _, r := range b.RejectedSources {
		rb.RejectedSources = append(rb.RejectedSources, adapters.ReportRejectedSource{
			ID:         r.ID,
			URL:        r.URL,
			CapturedAt: r.CapturedAt,
			Reason:     r.Reason,
		})
	}
	return rb
}

func contains(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func appendUnique(items []string, value string) []string {
	if contains(items, value) {
		return items
	}
	return append(items, value)
}

func dedupeSorted(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		seen[item] = struct{}{}
	}
	return keysSorted(seen)
}

func keysSorted(m map[string]struct{}) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
