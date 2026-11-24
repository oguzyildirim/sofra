// Package knowledge holds the rules for the knowledge base: which documents
// may answer questions, which are superseded, and how much each category is
// trusted. It does no I/O.
package knowledge

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Doc is one knowledge base document.
type Doc struct {
	ID       string
	Title    string
	Body     string
	Category string
	Tags     []string
	Date     string
	// Supersedes lists the old documents this one replaces. It is filled by
	// Curate.
	Supersedes []string
}

// Authority is how much a document category is trusted. Policy is the
// binding rule; FAQs and how-tos explain it; announcements are news and can
// be out of date. Support tickets and unknown categories are not a source.
func Authority(category string) float64 {
	switch category {
	case "policy":
		return 1.2
	case "faq", "howto":
		return 1.0
	case "announcement":
		return 0.8
	default:
		return 0
	}
}

var (
	oldSuffix     = regexp.MustCompile(`_(v0|old|archive)$`)
	versionSuffix = regexp.MustCompile(`_v(\d+)$`)
	baseSuffixes  = regexp.MustCompile(`(_(v\d+|old|archive|current))+$`)
)

// Curate returns the documents that may answer questions, in input
// order, and the ids of superseded ones. A document is superseded when its id
// ends in _v0, _old or _archive, its title says legacy or archive, it has the
// archive tag, or a higher _vN of the same base id exists. Documents with no
// authority (support tickets) are left out and not counted as superseded.
// Each current document lists the superseded documents of its base id.
func Curate(docs []Doc) (current []Doc, superseded []string) {
	latest := map[string]int{} // base id -> highest version number
	for _, d := range docs {
		if v, ok := version(d.ID); ok && Authority(d.Category) > 0 {
			latest[baseID(d.ID)] = max(latest[baseID(d.ID)], v)
		}
	}
	old := map[string][]string{} // base id -> superseded ids
	for _, d := range docs {
		if Authority(d.Category) == 0 {
			continue
		}
		if isSuperseded(d, latest) {
			superseded = append(superseded, d.ID)
			old[baseID(d.ID)] = append(old[baseID(d.ID)], d.ID)
			continue
		}
		current = append(current, d)
	}
	for i := range current {
		current[i].Supersedes = slices.Clone(old[baseID(current[i].ID)])
	}
	return current, superseded
}

func isSuperseded(d Doc, latest map[string]int) bool {
	title := strings.ToLower(d.Title)
	switch {
	case oldSuffix.MatchString(d.ID),
		strings.Contains(title, "legacy"),
		strings.Contains(title, "archive"),
		slices.Contains(d.Tags, "archive"):
		return true
	}
	v, ok := version(d.ID)
	return ok && v < latest[baseID(d.ID)]
}

func version(id string) (int, bool) {
	m := versionSuffix.FindStringSubmatch(id)
	if m == nil {
		return 0, false
	}
	v, err := strconv.Atoi(m[1])
	return v, err == nil
}

// baseID strips version and state suffixes: pol_delivery_fee_v1_old and
// pol_delivery_fee_v2 share the base pol_delivery_fee.
func baseID(id string) string { return baseSuffixes.ReplaceAllString(id, "") }

// OrderByAuthority returns the documents sorted by authority, keeping their
// retrieval rank within the same authority. The first one is the primary
// document an answer is built on.
func OrderByAuthority(ranked []Doc) []Doc {
	out := slices.Clone(ranked)
	slices.SortStableFunc(out, func(a, b Doc) int {
		switch x, y := Authority(a.Category), Authority(b.Category); {
		case x > y:
			return -1
		case x < y:
			return 1
		default:
			return 0
		}
	})
	return out
}
