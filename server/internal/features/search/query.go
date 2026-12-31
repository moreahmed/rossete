package search

import "strings"

// Explicit web-search syntax retains its precise PostgreSQL semantics. Plain
// words use literal fragments and optional close spelling, all terms required.
func plainTerms(query string) []string {
	if strings.ContainsRune(query, '"') {
		return nil
	}
	terms := strings.Fields(query)
	for _, term := range terms {
		if strings.EqualFold(term, "OR") || strings.HasPrefix(term, "-") {
			return nil
		}
	}
	return terms
}
