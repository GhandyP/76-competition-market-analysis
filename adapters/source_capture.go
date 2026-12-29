// Package adapters isolates local capture, normalization, confidentiality screening,
// source-quality scoring, market taxonomy classification, and report rendering from
// the core market-analysis domain.
package adapters

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var (
	// ErrRemoteCaptureDisallowed blocks live web fetching to enforce the no-browsing boundary.
	ErrRemoteCaptureDisallowed = errors.New("remote live capture is disallowed; provide a local file path")
	// ErrEmptyCapturePath indicates no source file path was supplied.
	ErrEmptyCapturePath = errors.New("capture path must not be empty")
)

var (
	whitespaceRE = regexp.MustCompile(`\s+`)
	nonAlphaNum  = regexp.MustCompile(`[^a-z0-9]+`)

	// Confidential and secret patterns screened before text enters the analysis pipeline.
	confidentialPatterns = []struct {
		label string
		re    *regexp.Regexp
	}{
		{"internal classification marker", regexp.MustCompile(`(?i)\b(internal[\s_-]+only|strictly[\s_-]+confidential|do[\s_-]+not[\s_-]+distribute|for[\s_-]+internal[\s_-]+use)\b|\[internal\]`)},
		{"google api key pattern", regexp.MustCompile(`\bAIza[0-9A-Za-z\-_]{20,}\b`)},
		{"generic api secret pattern", regexp.MustCompile(`(?i)\b(api[_-]?key|secret[_-]?key|access[_-]?token|password)\s*[:=]\s*["']?[A-Za-z0-9\-_]{8,}`)},
		{"github token pattern", regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{20,}\b`)},
		{"private key block", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)},
		{"internal financial memo marker", regexp.MustCompile(`(?i)\b(internal forecast|board-only|unannounced pricing memo|confidential revenue)\b`)},
	}

	trackingQueryParams = map[string]bool{
		"utm_source":   true,
		"utm_medium":   true,
		"utm_campaign": true,
		"utm_term":     true,
		"utm_content":  true,
		"fbclid":       true,
		"gclid":        true,
		"ref":          true,
		"source":       true,
	}

	categoryKeywords = map[string][]string{
		"pricing":      {"price", "pricing", "tier", "plan", "seat", "cost", "fee", "subscription", "billing", "month", "annual", "free tier", "enterprise"},
		"sla":          {"sla", "uptime", "availability", "99.9", "99.95", "99.99", "latency", "downtime", "support response", "incident"},
		"security":     {"soc 2", "soc2", "iso 27001", "iso27001", "gdpr", "hipaa", "encryption", "sso", "saml", "rbac", "audit log", "zero trust", "security", "compliance"},
		"capabilities": {"api", "sdk", "integration", "automation", "workflow", "analytics", "dashboard", "real-time", "streaming", "region", "multi-region", "deployment"},
		"market":       {"market", "adoption", "customer", "growth", "segment", "smb", "enterprise", "mid-market", "survey", "benchmark"},
	}

	segmentKeywords = map[string][]string{
		"enterprise": {"enterprise", "soc 2", "iso 27001", "saml", "sso", "99.99", "global", "regulated"},
		"mid-market": {"mid-market", "growing teams", "team plan", "business plan", "regional"},
		"smb":        {"smb", "startup", "small business", "self-serve", "free tier", "starter"},
		"developer":  {"api", "sdk", "cli", "developer", "open-source", "webhook"},
	}
)

// QualityResult reports the deterministic quality score and tier of a captured source.
type QualityResult struct {
	Score   int
	Tier    string
	Reasons []string
}

// TaxonomyResult summarizes the market domain, segments, and evidence categories matched by text.
type TaxonomyResult struct {
	Domain     string
	Segments   []string
	Categories []string
}

// ConfidentialFinding identifies a confidentiality policy match without exposing the secret value.
type ConfidentialFinding struct {
	Detected bool
	Reasons  []string
}

// LoadLocalSourceFile reads raw JSON bytes from a local filesystem path.
// It rejects HTTP/HTTPS/FTP URLs to guarantee the capture boundary never browses the web.
func LoadLocalSourceFile(path string) ([]byte, error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return nil, ErrEmptyCapturePath
	}

	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "ftp://") {
		return nil, fmt.Errorf("%w: %s", ErrRemoteCaptureDisallowed, trimmed)
	}

	clean := filepath.Clean(trimmed)
	data, err := os.ReadFile(clean)
	if err != nil {
		return nil, fmt.Errorf("read local source file %q: %w", clean, err)
	}
	return data, nil
}

// ParseCapturedAt parses RFC3339 timestamps or ISO YYYY-MM-DD dates into UTC time.
func ParseCapturedAt(raw string) (time.Time, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}, errors.New("capturedAt is empty")
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02",
	}
	for _, layout := range layouts {
		if ts, err := time.Parse(layout, trimmed); err == nil {
			return ts.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("unrecognized capturedAt format %q (expected RFC3339 or YYYY-MM-DD)", trimmed)
}

// NormalizeURL validates and canonicalizes a source URL for deterministic deduplication.
// It lowercases scheme and host, removes fragments, strips common tracking parameters,
// sorts remaining query parameters, and trims trailing slashes on non-root paths.
func NormalizeURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("URL is empty")
	}

	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("parse URL %q: %w", trimmed, err)
	}
	if parsed.Scheme == "" || parsed.Host == "" {
		return "", fmt.Errorf("URL %q must include scheme and host", trimmed)
	}

	parsed.Scheme = strings.ToLower(parsed.Scheme)
	parsed.Host = strings.ToLower(parsed.Host)
	parsed.Fragment = ""

	if parsed.Path != "/" {
		parsed.Path = strings.TrimRight(parsed.Path, "/")
	}

	if parsed.RawQuery != "" {
		q := parsed.Query()
		for key := range q {
			if trackingQueryParams[strings.ToLower(key)] {
				q.Del(key)
			}
		}
		parsed.RawQuery = q.Encode()
	}

	return parsed.String(), nil
}

// NormalizeText collapses repeated whitespace and trims leading/trailing spaces.
func NormalizeText(raw string) string {
	return strings.TrimSpace(whitespaceRE.ReplaceAllString(raw, " "))
}

// CanonicalKey produces a stable alphanumeric key used for deduplicating equivalent claims.
func CanonicalKey(parts ...string) string {
	joined := strings.ToLower(strings.Join(parts, " "))
	normalized := strings.Trim(nonAlphaNum.ReplaceAllString(joined, "-"), "-")
	return normalized
}

// ContentHash returns a short SHA-256 hex digest of normalized text for exact duplicate detection.
func ContentHash(text string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(NormalizeText(text))))
	return hex.EncodeToString(sum[:])[:16]
}

// ScanConfidential inspects metadata flags and content for confidential internal data or secrets.
// It never returns matched secret material in Reasons.
func ScanConfidential(explicitFlag bool, text string) ConfidentialFinding {
	var reasons []string
	if explicitFlag {
		reasons = append(reasons, "flagged confidential in source metadata")
	}
	for _, p := range confidentialPatterns {
		if p.re.MatchString(text) {
			reasons = append(reasons, p.label)
		}
	}
	return ConfidentialFinding{
		Detected: len(reasons) > 0,
		Reasons:  reasons,
	}
}

// InferSourceType derives a source type label when omitted in the input artifact.
func InferSourceType(rawType, canonicalURL string) string {
	if trimmed := strings.ToLower(strings.TrimSpace(rawType)); trimmed != "" {
		return trimmed
	}
	lower := strings.ToLower(canonicalURL)
	switch {
	case strings.Contains(lower, "pricing") || strings.Contains(lower, "plans"):
		return "pricing_page"
	case strings.Contains(lower, "docs") || strings.Contains(lower, "security") || strings.Contains(lower, "trust"):
		return "official_docs"
	case strings.Contains(lower, "press") || strings.Contains(lower, "news") || strings.Contains(lower, "blog"):
		return "press_release"
	case strings.Contains(lower, "report") || strings.Contains(lower, "analyst"):
		return "analyst_report"
	case strings.Contains(lower, "forum") || strings.Contains(lower, "rumor"):
		return "community_post"
	default:
		return "web_capture"
	}
}

// ScoreSourceQuality assigns a deterministic 0-100 score based on source authority,
// publisher attribution, text specificity, and freshness.
func ScoreSourceQuality(sourceType, publisher, text string, stale bool) QualityResult {
	score := 50
	var reasons []string

	switch strings.ToLower(strings.TrimSpace(sourceType)) {
	case "official_docs", "pricing_page", "sla_page", "security_trust_center":
		score += 30
		reasons = append(reasons, "primary vendor documentation (+30)")
	case "analyst_report", "regulatory_filing":
		score += 25
		reasons = append(reasons, "third-party analyst or filing (+25)")
	case "press_release", "release_notes":
		score += 15
		reasons = append(reasons, "vendor announcement (+15)")
	case "news_article", "web_capture":
		score += 5
		reasons = append(reasons, "secondary web capture (+5)")
	case "community_post", "social_post", "rumor":
		score -= 20
		reasons = append(reasons, "unverified community source (-20)")
	}

	if strings.TrimSpace(publisher) != "" {
		score += 10
		reasons = append(reasons, "attributed publisher (+10)")
	}

	if len(NormalizeText(text)) >= 60 {
		score += 10
		reasons = append(reasons, "substantive excerpt length (+10)")
	} else {
		score -= 10
		reasons = append(reasons, "short excerpt (-10)")
	}

	if stale {
		score -= 25
		reasons = append(reasons, "stale source penalty (-25)")
	}

	if score < 0 {
		score = 0
	}
	if score > 100 {
		score = 100
	}

	tier := "low"
	switch {
	case score >= 80:
		tier = "high"
	case score >= 55:
		tier = "medium"
	}

	return QualityResult{
		Score:   score,
		Tier:    tier,
		Reasons: reasons,
	}
}

// ClassifyTaxonomy maps captured text into deterministic market segments and categories.
func ClassifyTaxonomy(text string, extraTags ...string) TaxonomyResult {
	haystack := strings.ToLower(NormalizeText(text) + " " + strings.Join(extraTags, " "))

	categories := matchKeywords(haystack, categoryKeywords)
	if len(categories) == 0 {
		categories = []string{"general"}
	}
	segments := matchKeywords(haystack, segmentKeywords)
	if len(segments) == 0 {
		segments = []string{"unspecified"}
	}

	domain := "b2b_software"
	if strings.Contains(haystack, "cloud") || strings.Contains(haystack, "observability") || strings.Contains(haystack, "infrastructure") {
		domain = "cloud_infrastructure_and_ops"
	}

	return TaxonomyResult{
		Domain:     domain,
		Segments:   segments,
		Categories: categories,
	}
}

func matchKeywords(haystack string, dict map[string][]string) []string {
	var matched []string
	for label, keywords := range dict {
		for _, kw := range keywords {
			if strings.Contains(haystack, kw) {
				matched = append(matched, label)
				break
			}
		}
	}
	sort.Strings(matched)
	return matched
}

// IsUnsupportedLanguage detects hedged or speculative statements that should not be promoted as verified facts.
func IsUnsupportedLanguage(statement string) bool {
	lower := strings.ToLower(statement)
	markers := []string{
		"rumored", "unconfirmed", "reportedly", "allegedly",
		"speculate", "unverified", "anonymous source", "might launch",
		"without evidence", "hearsay", "gossip",
	}
	for _, m := range markers {
		if strings.Contains(lower, m) {
			return true
		}
	}
	return false
}
