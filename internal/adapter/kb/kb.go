// Package kb is the knowledge base retriever: BM25 over the current policy,
// FAQ, how-to and announcement documents, weighted by authority. It uses only
// the standard library.
package kb

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/oguzyildirim/sofra/internal/domain"
)

// BM25 parameters: the usual defaults. bm25K1 limits how much repeating a
// term helps; bm25B sets how much long documents are penalized.
const (
	bm25K1 = 1.2
	bm25B  = 0.75
)

// Index holds the current documents and their term statistics.
type Index struct {
	docs       []domain.Doc
	terms      []map[string]int // term frequencies per document
	lengths    []int
	avgLength  float64
	docFreq    map[string]int
	superseded []string
}

// Load reads knowledge/kb.jsonl, removes superseded documents and support
// tickets (domain.CurateKnowledge) and indexes the rest.
func Load(fsys fs.FS) (*Index, error) {
	raw, err := fs.ReadFile(fsys, "knowledge/kb.jsonl")
	if err != nil {
		return nil, fmt.Errorf("read knowledge/kb.jsonl: %w", err)
	}
	var all []domain.Doc
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for line := 1; sc.Scan(); line++ {
		if len(bytes.TrimSpace(sc.Bytes())) == 0 {
			continue
		}
		var d struct {
			ID       string   `json:"id"`
			Title    string   `json:"title"`
			Body     string   `json:"body"`
			Category string   `json:"category"`
			Tags     []string `json:"tags"`
			Date     *string  `json:"date"`
		}
		if err := json.Unmarshal(sc.Bytes(), &d); err != nil {
			return nil, fmt.Errorf("decode knowledge base line %d: %w", line, err)
		}
		doc := domain.Doc{ID: d.ID, Title: d.Title, Body: d.Body, Category: d.Category, Tags: d.Tags}
		if d.Date != nil {
			doc.Date = *d.Date
		}
		all = append(all, doc)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read knowledge/kb.jsonl: %w", err)
	}
	current, superseded := domain.CurateKnowledge(all)
	sort.Strings(superseded)
	ix := &Index{docs: current, docFreq: map[string]int{}, superseded: superseded}
	total := 0
	for _, d := range current {
		tf := map[string]int{}
		n := 0
		for _, tok := range tokenize(d.Title + " " + strings.Join(d.Tags, " ") + " " + d.Body) {
			tf[tok]++
			n++
		}
		for tok := range tf {
			ix.docFreq[tok]++
		}
		ix.terms = append(ix.terms, tf)
		ix.lengths = append(ix.lengths, n)
		total += n
	}
	if len(current) > 0 {
		ix.avgLength = float64(total) / float64(len(current))
	}
	return ix, nil
}

// Superseded returns the ids removed as superseded, sorted.
func (ix *Index) Superseded() []string { return slices.Clone(ix.superseded) }

// Search returns up to k documents, best first. The score is BM25 times the
// document's authority, so a policy beats an announcement on the same words.
func (ix *Index) Search(_ context.Context, query string, k int) ([]domain.Doc, error) {
	q := tokenize(query)
	if len(q) == 0 || k <= 0 {
		return nil, nil
	}
	type hit struct {
		i     int
		score float64
	}
	var hits []hit
	n := float64(len(ix.docs))
	for i, tf := range ix.terms {
		score := 0.0
		for _, term := range q {
			f := float64(tf[term])
			if f == 0 {
				continue
			}
			df := float64(ix.docFreq[term])
			idf := math.Log(1 + (n-df+0.5)/(df+0.5))
			norm := bm25K1 * (1 - bm25B + bm25B*float64(ix.lengths[i])/ix.avgLength)
			score += idf * f * (bm25K1 + 1) / (f + norm)
		}
		if score > 0 {
			hits = append(hits, hit{i: i, score: score * domain.Authority(ix.docs[i].Category)})
		}
	}
	sort.Slice(hits, func(x, y int) bool {
		if hits[x].score != hits[y].score {
			return hits[x].score > hits[y].score
		}
		return ix.docs[hits[x].i].ID < ix.docs[hits[y].i].ID
	})
	out := make([]domain.Doc, 0, min(k, len(hits)))
	for _, h := range hits[:min(k, len(hits))] {
		d := ix.docs[h.i]
		d.Tags = slices.Clone(d.Tags)
		d.Supersedes = slices.Clone(d.Supersedes)
		out = append(out, d)
	}
	return out, nil
}

// turkishFold maps Turkish letters to their ASCII base, so "İstanbul",
// "istanbul" and "ıstanbul" are the same term.
var turkishFold = strings.NewReplacer(
	"İ", "i", "I", "i", "ı", "i",
	"Ş", "s", "ş", "s", "Ç", "c", "ç", "c",
	"Ğ", "g", "ğ", "g", "Ö", "o", "ö", "o", "Ü", "u", "ü", "u",
)

// stopWords are common English words that carry no topic.
var stopWords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`a an and are as at be by can do does for from has have how i if in
		is it its me my of on or our so than that the their them then there this to too was we what
		when where which who why will with you your`) {
		m[w] = true
	}
	return m
}()

// tokenize lower-cases, folds Turkish letters, splits on anything that is not
// a letter or digit, and drops stop words.
func tokenize(s string) []string {
	s = strings.ToLower(turkishFold.Replace(s))
	words := strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	out := words[:0]
	for _, w := range words {
		if !stopWords[w] {
			out = append(out, w)
		}
	}
	return out
}
