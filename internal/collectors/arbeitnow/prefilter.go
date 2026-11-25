package arbeitnow

import "strings"

// defaultKeywords is the relevance allow set for the prefilter.
//
// The API has no search parameter, so the whole ~6.7k-row feed arrives on every run while
// only a couple of dozen rows are relevant to a stack profile. Enrich bills every stored
// job with a description of 800+ chars and arbeitnow descriptions run past 4 KB, so this
// filter is what keeps the source from putting thousands of paid LLM items into the
// pipeline. It is a collector config field with a default list, not a profile read.
//
// The list stays at the named stacks on purpose. Matching is a case-insensitive substring,
// so "vue" already covers "Vue.js" / "vuejs" and "node" covers "Node.js" / "nodejs"; the Go
// spellings are listed because "golang" does not match "Go Developer". Role words
// ("frontend", "backend", "software engineer", …) are deliberately absent: they multiply the
// kept rows far past the couple of dozen this feed actually holds for a stack profile, and
// every kept row costs a job-page fetch, an apply fetch and a paid 4 KB enrich item.
// Widen it per deployment with JOBHOUND_COLLECTOR_ARBEITNOW_KEYWORDS, not here.
var defaultKeywords = []string{
	"vue", "nuxt",
	"typescript",
	"node",
	"golang", "go developer", "go engineer",
}

// DefaultKeywords is the allow set used when nothing overrides it.
func DefaultKeywords() []string {
	return append([]string(nil), defaultKeywords...)
}

// KeepRow reports whether a list row survives the relevance prefilter: its title or one of
// its tags must contain one of the keywords, case-insensitively. An empty keyword set keeps
// every row.
func KeepRow(w jobWire, keywords []string) bool {
	if len(keywords) == 0 {
		return true
	}
	fields := make([]string, 0, len(w.Tags)+1)
	fields = append(fields, strings.ToLower(strings.TrimSpace(w.Title)))
	for _, t := range w.Tags {
		fields = append(fields, strings.ToLower(strings.TrimSpace(t)))
	}
	for _, kw := range keywords {
		k := strings.ToLower(strings.TrimSpace(kw))
		if k == "" {
			continue
		}
		for _, f := range fields {
			if f != "" && strings.Contains(f, k) {
				return true
			}
		}
	}
	return false
}
