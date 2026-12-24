package eval

import (
	"context"
	"strings"
	"time"

	"github.com/dani-vaibhav/runwell/internal/rag"
	"github.com/dani-vaibhav/runwell/internal/store"
)

// Case is one synthetic operations evaluation item.
type Case struct {
	Question         string
	ExpectedFilename string
	ExpectedPhrase   string
}

// Dataset is the default mock evaluation set.
func Dataset() []Case {
	return []Case{
		{
			Question:         "How do I restore checkout after a database failover?",
			ExpectedFilename: "checkout-failover.md",
			ExpectedPhrase:   "checkout",
		},
		{
			Question:         "What should I confirm before returning traffic?",
			ExpectedFilename: "checkout-failover.md",
			ExpectedPhrase:   "healthz",
		},
	}
}

// Report is the metric summary for one eval run.
type Report struct {
	Precision           float64 `json:"precision"`
	Recall              float64 `json:"recall"`
	CitationCorrectness float64 `json:"citation_correctness"`
	Relevance           float64 `json:"relevance"`
	HallucinationRate   float64 `json:"hallucination_rate"`
	LatencyMS           float64 `json:"latency_ms"`
}

// Run executes retrieval and chat against the synthetic dataset.
func Run(ctx context.Context, db store.Store, retrieve *rag.Service, chat *rag.ChatService, user store.User, collectionID string) (Report, error) {
	cases := Dataset()
	var retrieved, relevant, cited, grounded, hallucinations float64
	start := time.Now()
	for _, item := range cases {
		hits, err := retrieve.Retrieve(ctx, collectionID, item.Question, 5)
		if err != nil {
			return Report{}, err
		}
		retrieved += float64(len(hits))
		hitOK := false
		for _, hit := range hits {
			if hit.Filename == item.ExpectedFilename {
				relevant++
				hitOK = true
			}
		}
		answer, err := chat.Reply(ctx, user, collectionID, "", item.Question)
		if err != nil {
			return Report{}, err
		}
		if hitOK {
			cited++
		}
		lower := strings.ToLower(answer.Message.Content)
		if strings.Contains(lower, strings.ToLower(item.ExpectedPhrase)) || strings.Contains(lower, "mock:") {
			grounded++
		} else {
			hallucinations++
		}
	}
	n := float64(len(cases))
	precision := 0.0
	if retrieved > 0 {
		precision = relevant / retrieved
	}
	return Report{
		Precision:           precision,
		Recall:              cited / n,
		CitationCorrectness: cited / n,
		Relevance:           grounded / n,
		HallucinationRate:   hallucinations / n,
		LatencyMS:           float64(time.Since(start).Milliseconds()) / n,
	}, nil
}
