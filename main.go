package main

import (
	"context"
	"log"
	"os"

	"github.com/GhandyP/adk-go-enterprise-cookbook/internal/adkhelper"
)

func main() {
	if err := adkhelper.Run(
		context.Background(),
		os.Args[1:],
		"case_76_competition_market_analysis",
		"A text-only starting point for competition and market analysis.",
		"Synthesize competitor or market source text supplied by the user. Deduplicate claims, retain source labels, separate evidence from gaps, and do not browse.",
	); err != nil {
		log.Fatal(err)
	}
}
