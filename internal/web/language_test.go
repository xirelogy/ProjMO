package web

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The English key is also the no-script fallback. Both translations must
// preserve exactly the same slots, although they can reorder them.
func TestReaderMessages(t *testing.T) {
	var messages map[string][]string
	if err := json.Unmarshal([]byte(readerMessages), &messages); err != nil {
		t.Fatal(err)
	}
	slot := regexp.MustCompile(`\{[0-9]+\}`)
	slots := func(s string) []string {
		found := slot.FindAllString(s, -1)
		slices.Sort(found)
		return found
	}
	for source, pair := range messages {
		if len(pair) != 2 || strings.TrimSpace(source) == "" {
			t.Errorf("need English, Simplified and Traditional Chinese for %q", source)
		}
		for _, translated := range pair {
			if strings.TrimSpace(translated) == "" || !slices.Equal(slots(source), slots(translated)) {
				t.Errorf("empty or mismatched translation for %q: %q", source, translated)
			}
		}
	}
	// Check fixed UI labels and accessible attributes independently of which
	// screens the browser tests exercise. Counts and variants are tested live.
	for _, pattern := range []string{
		` data-ui>([^<>{}]+)</`,
		` (?:title|placeholder|aria-label)="([^"{}]+)"`,
	} {
		for _, match := range regexp.MustCompile(pattern).FindAllStringSubmatch(browserHTML, -1) {
			text := strings.TrimSpace(match[1])
			if _, ok := messages[text]; !ok {
				t.Errorf("missing UI message %q", text)
			}
		}
	}
}
