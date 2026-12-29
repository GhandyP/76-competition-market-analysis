package main

import (
	"errors"
	"time"
)

const (
	// DefaultModel matches the ADK Go v2.2.0 cookbook convention.
	DefaultModel = "gemini-flash-latest"

	// DefaultMaxAgeDays defines the default staleness threshold for captured sources.
	DefaultMaxAgeDays = 90

	// DefaultBriefTitle is used when no custom title is supplied.
	DefaultBriefTitle = "Competition and Market Analysis Brief"

	// DefaultDisclaimer is attached to every generated brief.
	DefaultDisclaimer = "Synthesized strictly from locally captured sources. No live browsing performed. Reviewer approval is required before distribution."
)

var (
	// ErrInvalidSource indicates a captured source is missing required fields or has an invalid timestamp/URL.
	ErrInvalidSource = errors.New("invalid captured source")
	// ErrBrowsingDisallowed indicates an attempt to fetch or browse a live remote resource.
	ErrBrowsingDisallowed = errors.New("live browsing is disallowed; supply locally captured sources")
	// ErrConfidentialSource indicates a source contains confidential internal data and cannot be included.
	ErrConfidentialSource = errors.New("confidential internal source quarantined")
	// ErrMissingReviewer indicates approval was requested without a reviewer identifier.
	ErrMissingReviewer = errors.New("reviewer name is required for approval")
	// ErrUnapprovedBrief indicates publication was attempted before reviewer approval.
	ErrUnapprovedBrief = errors.New("market brief cannot be published without reviewer approval")
	// ErrMissingAPIKey indicates live ADK execution was requested without GOOGLE_API_KEY.
	ErrMissingAPIKey = errors.New("GOOGLE_API_KEY is required when running in adk mode")
	// ErrUntraceableClaim indicates a synthesized claim lacks a valid captured source or date.
	ErrUntraceableClaim = errors.New("claim lacks traceable captured source evidence")
)

// ApprovalStatus tracks the publication gate lifecycle for a MarketBrief.
type ApprovalStatus string

const (
	ApprovalPending  ApprovalStatus = "pending"
	ApprovalApproved ApprovalStatus = "approved"
	ApprovalRejected ApprovalStatus = "rejected"
)

// CapturedSource is the input contract for a locally captured market artifact.
// Core fields match the required contract: {URL, capturedAt, text}.
type CapturedSource struct {
	ID               string           `json:"id,omitempty"`
	URL              string           `json:"URL"`
	CapturedAt       string           `json:"capturedAt"`
	Text             string           `json:"text"`
	Publisher        string           `json:"publisher,omitempty"`
	SourceType       string           `json:"sourceType,omitempty"`
	Competitor       string           `json:"competitor,omitempty"`
	Confidential     bool             `json:"confidential,omitempty"`
	Tags             []string         `json:"tags,omitempty"`
	StructuredClaims []ClaimCandidate `json:"structuredClaims,omitempty"`
}

// ClaimCandidate represents an explicitly supplied claim assertion inside a captured source.
type ClaimCandidate struct {
	Competitor string `json:"competitor"`
	Category   string `json:"category"`
	Statement  string `json:"statement"`
	Excerpt    string `json:"excerpt,omitempty"`
	Supported  *bool  `json:"supported,omitempty"`
}

// NormalizedSource is a validated, sanitized, non-confidential source ready for synthesis.
type NormalizedSource struct {
	ID               string
	URL              string
	CanonicalURL     string
	ContentHash      string
	CapturedAt       time.Time
	Text             string
	Publisher        string
	SourceType       string
	Competitor       string
	Tags             []string
	QualityScore     int
	QualityTier      string
	AgeDays          int
	Stale            bool
	Categories       []string
	Segments         []string
	StructuredClaims []ClaimCandidate
}

// Competitor summarizes observed facts and evidence gaps for a single competitor.
type Competitor struct {
	Name            string   `json:"name"`
	Segment         string   `json:"segment,omitempty"`
	Positioning     string   `json:"positioning,omitempty"`
	PricingTier     string   `json:"pricingTier,omitempty"`
	KeyCapabilities []string `json:"keyCapabilities,omitempty"`
	SourceIDs       []string `json:"sourceIds"`
	ClaimCount      int      `json:"claimCount"`
	MissingFields   []string `json:"missingFields,omitempty"`
}

// Claim is a deduplicated market assertion linked to one or more captured Evidence items.
type Claim struct {
	ID               string   `json:"id"`
	Competitor       string   `json:"competitor"`
	Category         string   `json:"category"`
	Statement        string   `json:"statement"`
	NormalizedKey    string   `json:"normalizedKey"`
	Confidence       string   `json:"confidence"`
	Status           string   `json:"status"`
	EvidenceIDs      []string `json:"evidenceIds"`
	SourceIDs        []string `json:"sourceIds"`
	LatestCapturedAt string   `json:"latestCapturedAt"`
	DuplicateCount   int      `json:"duplicateCount"`
}

// Evidence binds a claim back to a specific captured source, URL, excerpt, and capture date.
type Evidence struct {
	ID           string `json:"id"`
	SourceID     string `json:"sourceId"`
	URL          string `json:"url"`
	CapturedAt   string `json:"capturedAt"`
	Excerpt      string `json:"excerpt"`
	Publisher    string `json:"publisher,omitempty"`
	SourceType   string `json:"sourceType"`
	QualityScore int    `json:"qualityScore"`
	Stale        bool   `json:"stale"`
}

// Gap explicitly reports missing coverage, stale sources, unsupported conclusions, or quarantined inputs.
type Gap struct {
	ID             string   `json:"id"`
	Kind           string   `json:"kind"`
	Severity       string   `json:"severity"`
	Competitor     string   `json:"competitor,omitempty"`
	Description    string   `json:"description"`
	SourceIDs      []string `json:"sourceIds,omitempty"`
	Recommendation string   `json:"recommendation"`
}

// StaleSource records a captured source whose age exceeds the configured maxAgeDays threshold.
type StaleSource struct {
	ID         string `json:"id"`
	URL        string `json:"url"`
	CapturedAt string `json:"capturedAt"`
	AgeDays    int    `json:"ageDays"`
	MaxAgeDays int    `json:"maxAgeDays"`
}

// RejectedSource records a source excluded during capture, validation, or confidential-data screening.
type RejectedSource struct {
	ID         string `json:"id"`
	URL        string `json:"url"`
	CapturedAt string `json:"capturedAt,omitempty"`
	Reason     string `json:"reason"`
}

// SourceQualitySummary aggregates ingestion, deduplication, staleness, and safety counts.
type SourceQualitySummary struct {
	TotalInput           int     `json:"totalInput"`
	Accepted             int     `json:"accepted"`
	Deduplicated         int     `json:"deduplicated"`
	Stale                int     `json:"stale"`
	RejectedConfidential int     `json:"rejectedConfidential"`
	RejectedInvalid      int     `json:"rejectedInvalid"`
	AverageQualityScore  float64 `json:"averageQualityScore"`
}

// MarketTaxonomy classifies the captured source set by domain, segments, and evidence categories.
type MarketTaxonomy struct {
	Domain     string   `json:"domain"`
	Segments   []string `json:"segments"`
	Categories []string `json:"categories"`
}

// ApprovalRecord stores reviewer sign-off required before brief distribution.
type ApprovalRecord struct {
	Status     ApprovalStatus `json:"status"`
	Reviewer   string         `json:"reviewer,omitempty"`
	ReviewedAt string         `json:"reviewedAt,omitempty"`
	Notes      string         `json:"notes,omitempty"`
}

// MarketBrief is the output contract for a traceable, dated, reviewer-gated market brief.
// Core fields match the required contract: {competitors[], claims[], evidence[], gaps[], asOf}.
type MarketBrief struct {
	Title           string               `json:"title"`
	AsOf            string               `json:"asOf"`
	Competitors     []Competitor         `json:"competitors"`
	Claims          []Claim              `json:"claims"`
	Evidence        []Evidence           `json:"evidence"`
	Gaps            []Gap                `json:"gaps"`
	StaleSources    []StaleSource        `json:"staleSources,omitempty"`
	RejectedSources []RejectedSource     `json:"rejectedSources,omitempty"`
	QualitySummary  SourceQualitySummary `json:"qualitySummary"`
	Taxonomy        MarketTaxonomy       `json:"taxonomy"`
	Approval        ApprovalRecord       `json:"approval"`
	Disclaimer      string               `json:"disclaimer"`
}

// AnalysisConfig controls staleness evaluation, brief metadata, and coverage checks.
type AnalysisConfig struct {
	Title                    string
	AsOf                     time.Time
	MaxAgeDays               int
	ExpectedCompetitorFields []string
}

// DefaultAnalysisConfig returns reproducible defaults anchored to the provided reference time.
func DefaultAnalysisConfig(asOf time.Time) AnalysisConfig {
	if asOf.IsZero() {
		asOf = time.Now().UTC()
	}
	return AnalysisConfig{
		Title:                    DefaultBriefTitle,
		AsOf:                     asOf.UTC(),
		MaxAgeDays:               DefaultMaxAgeDays,
		ExpectedCompetitorFields: []string{"pricing", "sla", "security"},
	}
}
