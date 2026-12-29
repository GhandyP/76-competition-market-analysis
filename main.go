package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/GhandyP/76-competition-market-analysis/adapters"
)

type cliOptions struct {
	mode       string
	sources    string
	asOf       string
	maxAgeDays int
	format     string
	title      string
	approve    bool
	reviewer   string
	notes      string
	prompt     string
	out        string
}

func main() {
	if err := runCLI(context.Background(), os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func runCLI(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	opts, err := parseFlags(args)
	if err != nil {
		return err
	}

	asOf, err := resolveAsOf(opts.asOf)
	if err != nil {
		return err
	}

	raw, err := LoadCapturedSources(opts.sources)
	if err != nil {
		return err
	}

	cfg := DefaultAnalysisConfig(asOf)
	cfg.Title = opts.title
	cfg.MaxAgeDays = opts.maxAgeDays

	mode := strings.ToLower(strings.TrimSpace(opts.mode))
	if mode == "auto" {
		if strings.TrimSpace(os.Getenv("GOOGLE_API_KEY")) != "" {
			mode = "adk"
		} else {
			mode = "local"
			fmt.Fprintln(stderr, "info: GOOGLE_API_KEY not set; running deterministic local synthesis mode.")
		}
	}

	var output []byte
	switch mode {
	case "local":
		brief, err := AnalyzeSources(raw, cfg)
		if err != nil {
			return err
		}
		if opts.approve {
			if err := ApproveBrief(&brief, opts.reviewer, opts.notes, time.Now().UTC()); err != nil {
				return err
			}
			output, err = PublishBrief(brief, opts.format)
			if err != nil {
				return err
			}
		} else {
			output, err = RenderBrief(brief, opts.format)
			if err != nil {
				return err
			}
		}
	case "adk":
		text, err := RunADKSession(ctx, opts.prompt, raw, cfg)
		if err != nil {
			return err
		}
		output = []byte(text + "\n")
	default:
		return fmt.Errorf("unsupported mode %q (expected local, adk, or auto)", opts.mode)
	}

	if strings.TrimSpace(opts.out) != "" {
		cleanOut := filepath.Clean(opts.out)
		if err := os.WriteFile(cleanOut, output, 0o600); err != nil {
			return fmt.Errorf("write output file %q: %w", cleanOut, err)
		}
		fmt.Fprintf(stderr, "wrote %d bytes to %s\n", len(output), cleanOut)
		return nil
	}

	_, err = stdout.Write(output)
	return err
}

func parseFlags(args []string) (cliOptions, error) {
	fs := flag.NewFlagSet("competition-market-analysis", flag.ContinueOnError)
	var opts cliOptions

	fs.StringVar(&opts.mode, "mode", "local", "execution mode: local (offline deterministic), adk (live Gemini ADK session), or auto")
	fs.StringVar(&opts.sources, "sources", "testdata/sources.json", "local JSON file containing CapturedSource records (remote URLs rejected)")
	fs.StringVar(&opts.asOf, "as-of", "", "reference date in YYYY-MM-DD or RFC3339 format (defaults to current UTC date)")
	fs.IntVar(&opts.maxAgeDays, "max-age-days", DefaultMaxAgeDays, "staleness threshold in days")
	fs.StringVar(&opts.format, "format", "markdown", "output format for local mode: markdown or json")
	fs.StringVar(&opts.title, "title", DefaultBriefTitle, "title for the generated MarketBrief")
	fs.BoolVar(&opts.approve, "approve", false, "record reviewer approval and run publication gate before emitting output")
	fs.StringVar(&opts.reviewer, "reviewer", "", "reviewer identifier (required with -approve)")
	fs.StringVar(&opts.notes, "notes", "", "optional reviewer approval notes")
	fs.StringVar(&opts.prompt, "prompt", defaultADKPrompt, "prompt for adk mode")
	fs.StringVar(&opts.out, "out", "", "optional output file path (defaults to stdout)")

	if err := fs.Parse(args); err != nil {
		return cliOptions{}, err
	}
	return opts, nil
}

func resolveAsOf(raw string) (time.Time, error) {
	if strings.TrimSpace(raw) == "" {
		return time.Now().UTC(), nil
	}
	return adapters.ParseCapturedAt(raw)
}
