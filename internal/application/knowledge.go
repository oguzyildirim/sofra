package application

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/oguzyildirim/sofra/internal/domain/knowledge"
)

// KnowledgeTopK is how many documents search_knowledge returns. The eval
// scores recall over the same number.
const KnowledgeTopK = 5

const knowledgeToolName = "search_knowledge"

const announcementCategory = "announcement"

// announcementRule goes with every announcement in search results.
const announcementRule = "not authoritative: an announcement may be out of date. Whether a restaurant is open, " +
	"its menu, prices and delivery areas come only from search_restaurants and get_menu."

func (a *Assistant) knowledgeTool() tool {
	return tool{
		spec: ToolSpec{
			Name: knowledgeToolName,
			Description: fmt.Sprintf("Search Sofra's policies, FAQs, how-tos and announcements. Returns the top %d current documents ", KnowledgeTopK) +
				"(old versions and support tickets are never returned), each with its category and authority: " +
				"policy is the binding rule and wins over FAQ/how-to, which win over announcements. " +
				"Answer only from the documents; if they do not answer the question, use decision \"unknown\". " +
				"Cite the ids you used in kb_doc_ids.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"}},"required":["query"],"additionalProperties":false}`),
		},
		run: a.searchKnowledge,
	}
}

func (a *Assistant) searchKnowledge(ctx context.Context, t *turn, input json.RawMessage) (envelope, error) {
	var in struct {
		Query string `json:"query"`
	}
	if err := decodeInput(input, &in); err != nil {
		return envelope{}, err
	}
	if strings.TrimSpace(in.Query) == "" {
		return envelope{}, toolErrorf("query must not be empty")
	}
	docs, err := a.retriever.Search(ctx, in.Query, KnowledgeTopK)
	if err != nil {
		return envelope{}, fmt.Errorf("search knowledge: %w", err)
	}
	t.addDocs(docs)
	results := make([]map[string]any, 0, len(docs))
	for _, d := range docs {
		supersedes := d.Supersedes
		if supersedes == nil {
			supersedes = []string{}
		}
		r := map[string]any{
			"id":         d.ID,
			"title":      d.Title,
			"body":       d.Body,
			"category":   d.Category,
			"date":       d.Date,
			"authority":  knowledge.Authority(d.Category),
			"supersedes": supersedes,
		}
		if d.Category == announcementCategory {
			// Case rule 7: many announcements are out of date (closures,
			// area launches, menu changes). Say it next to the data.
			r["current_state"] = announcementRule
		}
		results = append(results, r)
	}
	return envelope{Source: "kb.jsonl", UntrustedTextFields: []string{"title", "body"}, Data: results}, nil
}
