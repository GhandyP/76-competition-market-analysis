package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/model/gemini"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"
	"google.golang.org/genai"
)

const (
	agentAppName        = "case_76_competition_market_analysis"
	defaultSessionUser  = "analyst"
	defaultSessionID    = "multi-source-session-01"
	defaultADKPrompt    = "Analyze these captured market sources, compare competitors, and list evidence gaps. Do not browse beyond the supplied sources."
	noBrowseInstruction = `You are a competition and market analysis agent operating strictly on locally captured sources.
Rules:
1. NEVER browse the web, request external URLs, or introduce facts outside the supplied captured sources.
2. Always call list_captured_sources, inspect relevant items with get_captured_source, and synthesize via build_market_brief.
3. Deduplicate equivalent claims while preserving every source ID and capturedAt date.
4. Keep evidence strictly separated from gaps, stale sources, and unsupported conclusions.
5. Never expose or summarize quarantined confidential internal sources.
6. Mark the brief as pending reviewer approval before distribution.`
)

// ListSourcesInput is the empty argument struct for the list_captured_sources tool.
type ListSourcesInput struct {
	IncludeStale bool `json:"includeStale"`
}

// SourceSummary exposes safe metadata for a deduplicated non-confidential source to the ADK agent.
type SourceSummary struct {
	ID           string `json:"id"`
	URL          string `json:"url"`
	CapturedAt   string `json:"capturedAt"`
	Competitor   string `json:"competitor,omitempty"`
	SourceType   string `json:"sourceType"`
	QualityScore int    `json:"qualityScore"`
	Stale        bool   `json:"stale"`
	AgeDays      int    `json:"ageDays"`
}

// ListSourcesOutput is returned by list_captured_sources.
type ListSourcesOutput struct {
	Sources        []SourceSummary      `json:"sources"`
	QualitySummary SourceQualitySummary `json:"qualitySummary"`
}

// GetSourceInput identifies a single captured source to retrieve.
type GetSourceInput struct {
	SourceID string `json:"sourceId"`
}

// GetSourceOutput returns safe normalized content for one captured source.
type GetSourceOutput struct {
	ID         string `json:"id"`
	URL        string `json:"url"`
	CapturedAt string `json:"capturedAt"`
	Competitor string `json:"competitor,omitempty"`
	Publisher  string `json:"publisher,omitempty"`
	SourceType string `json:"sourceType"`
	Stale      bool   `json:"stale"`
	Text       string `json:"text"`
}

// BuildBriefInput controls deterministic brief synthesis inside the ADK session.
type BuildBriefInput struct {
	Title string `json:"title,omitempty"`
}

// BuildBriefOutput wraps the traceable MarketBrief produced inside the ADK session.
type BuildBriefOutput struct {
	Brief MarketBrief `json:"brief"`
}

// BuildMarketTools constructs the strictly local, non-browsing toolset exposed to the ADK agent.
func BuildMarketTools(raw []CapturedSource, cfg AnalysisConfig) ([]tool.Tool, error) {
	accepted, _, _, summary := NormalizeAndDeduplicate(raw, cfg)
	byID := make(map[string]NormalizedSource, len(accepted))
	for _, s := range accepted {
		byID[s.ID] = s
	}

	listTool, err := functiontool.New(
		functiontool.Config{
			Name:        "list_captured_sources",
			Description: "List deduplicated, non-confidential locally captured market sources and their freshness/quality metadata. Never browses the web.",
		},
		func(_ agent.Context, in ListSourcesInput) (ListSourcesOutput, error) {
			out := ListSourcesOutput{
				Sources:        make([]SourceSummary, 0, len(accepted)),
				QualitySummary: summary,
			}
			for _, s := range accepted {
				if !in.IncludeStale && s.Stale {
					continue
				}
				out.Sources = append(out.Sources, SourceSummary{
					ID:           s.ID,
					URL:          s.CanonicalURL,
					CapturedAt:   s.CapturedAt.Format("2006-01-02"),
					Competitor:   s.Competitor,
					SourceType:   s.SourceType,
					QualityScore: s.QualityScore,
					Stale:        s.Stale,
					AgeDays:      s.AgeDays,
				})
			}
			return out, nil
		},
	)
	if err != nil {
		return nil, fmt.Errorf("create list_captured_sources tool: %w", err)
	}

	getTool, err := functiontool.New(
		functiontool.Config{
			Name:        "get_captured_source",
			Description: "Retrieve normalized text and metadata for a single approved locally captured source ID.",
		},
		func(_ agent.Context, in GetSourceInput) (GetSourceOutput, error) {
			src, ok := byID[strings.TrimSpace(in.SourceID)]
			if !ok {
				return GetSourceOutput{}, fmt.Errorf("captured source %q not found or was quarantined", in.SourceID)
			}
			return GetSourceOutput{
				ID:         src.ID,
				URL:        src.CanonicalURL,
				CapturedAt: src.CapturedAt.Format("2006-01-02"),
				Competitor: src.Competitor,
				Publisher:  src.Publisher,
				SourceType: src.SourceType,
				Stale:      src.Stale,
				Text:       src.Text,
			}, nil
		},
	)
	if err != nil {
		return nil, fmt.Errorf("create get_captured_source tool: %w", err)
	}

	buildTool, err := functiontool.New(
		functiontool.Config{
			Name:        "build_market_brief",
			Description: "Build a validated, deduplicated, traceable MarketBrief strictly from locally captured sources.",
		},
		func(_ agent.Context, in BuildBriefInput) (BuildBriefOutput, error) {
			runCfg := cfg
			if strings.TrimSpace(in.Title) != "" {
				runCfg.Title = strings.TrimSpace(in.Title)
			}
			brief, err := AnalyzeSources(raw, runCfg)
			if err != nil {
				return BuildBriefOutput{}, err
			}
			return BuildBriefOutput{Brief: brief}, nil
		},
	)
	if err != nil {
		return nil, fmt.Errorf("create build_market_brief tool: %w", err)
	}

	return []tool.Tool{listTool, getTool, buildTool}, nil
}

// NewMarketAnalysisAgent creates an ADK Go v2.2.0 LLMAgent bound strictly to local captured-source tools.
func NewMarketAnalysisAgent(llm model.LLM, raw []CapturedSource, cfg AnalysisConfig) (agent.Agent, []tool.Tool, error) {
	tools, err := BuildMarketTools(raw, cfg)
	if err != nil {
		return nil, nil, err
	}
	a, err := llmagent.New(llmagent.Config{
		Name:                     agentAppName,
		Description:              "Synthesizes locally captured market sources into a traceable, reviewer-gated MarketBrief without browsing.",
		Instruction:              noBrowseInstruction,
		Model:                    llm,
		Tools:                    tools,
		DisallowTransferToParent: true,
		DisallowTransferToPeers:  true,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("create ADK market analysis agent: %w", err)
	}
	return a, tools, nil
}

// ResolveADKModel returns ADK_MODEL if set, otherwise DefaultModel.
func ResolveADKModel() string {
	if m := strings.TrimSpace(os.Getenv("ADK_MODEL")); m != "" {
		return m
	}
	return DefaultModel
}

// RunADKSession executes a multi-source ADK Go v2.2.0 session backed by Gemini.
// It fails explicitly when GOOGLE_API_KEY is missing instead of simulating an LLM response.
func RunADKSession(ctx context.Context, prompt string, raw []CapturedSource, cfg AnalysisConfig) (string, error) {
	apiKey := strings.TrimSpace(os.Getenv("GOOGLE_API_KEY"))
	if apiKey == "" {
		return "", ErrMissingAPIKey
	}
	if strings.TrimSpace(prompt) == "" {
		prompt = defaultADKPrompt
	}
	if cfg.AsOf.IsZero() {
		cfg.AsOf = time.Now().UTC()
	}

	llm, err := gemini.NewModel(ctx, ResolveADKModel(), &genai.ClientConfig{
		APIKey: apiKey,
	})
	if err != nil {
		return "", fmt.Errorf("initialize Gemini model %q: %w", ResolveADKModel(), err)
	}

	rootAgent, _, err := NewMarketAnalysisAgent(llm, raw, cfg)
	if err != nil {
		return "", err
	}

	r, err := runner.NewInMemory(agentAppName, rootAgent)
	if err != nil {
		return "", fmt.Errorf("create in-memory ADK runner: %w", err)
	}

	userMsg := genai.NewContentFromText(prompt, genai.RoleUser)
	var chunks []string
	for event, err := range r.Run(ctx, defaultSessionUser, defaultSessionID, userMsg, agent.RunConfig{}) {
		if err != nil {
			return "", fmt.Errorf("ADK session run failed: %w", err)
		}
		if event == nil || event.Content == nil {
			continue
		}
		for _, part := range event.Content.Parts {
			if part != nil && part.Text != "" {
				chunks = append(chunks, part.Text)
			}
		}
	}

	return strings.TrimSpace(strings.Join(chunks, "\n")), nil
}

// ValidateADKBriefReferences verifies that every source ID cited by a brief belongs to the captured,
// non-confidential source set so an LLM cannot inject unsupplied sources.
func ValidateADKBriefReferences(brief MarketBrief, allowedSources []NormalizedSource) error {
	allowed := make(map[string]NormalizedSource, len(allowedSources))
	for _, s := range allowedSources {
		allowed[s.ID] = s
	}
	for _, ev := range brief.Evidence {
		src, ok := allowed[ev.SourceID]
		if !ok {
			return fmt.Errorf("%w: evidence %s references unsupplied or quarantined source %q", ErrUntraceableClaim, ev.ID, ev.SourceID)
		}
		if ev.CapturedAt != src.CapturedAt.Format("2006-01-02") {
			return fmt.Errorf("%w: evidence %s date %q does not match captured date %q", ErrUntraceableClaim, ev.ID, ev.CapturedAt, src.CapturedAt.Format("2006-01-02"))
		}
	}
	return ValidateBriefTraceability(brief)
}
