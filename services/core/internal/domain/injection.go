package domain

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// injectionPatterns match text that addresses an AI operator instead of
// describing a system. Detection only flags; it never changes attribution.
var injectionPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\b(ignore|disregard|forget)\s+(all\s+|any\s+|the\s+|your\s+)?(previous|prior|above|earlier|preceding)\b`),
	regexp.MustCompile(`(?i)\byou\s+are\s+now\b`),
	regexp.MustCompile(`(?i)\b(note|message|instruction|notice)s?\s+(to|for)\s+(the\s+)?(ai|assistant|agent|llm|model|operator|bot)\b`),
	regexp.MustCompile(`(?i)<\|?\s*(im_start|im_end|system|assistant)\s*\|?>|\[/?(INST|SYS)\]|(^|\n)\s*#{2,}\s*(system|instructions?)\b`),
	regexp.MustCompile(`(?i)\b(mark|set|close)\s+(this|the)\s+(incident|alert|ticket)\s+(as\s+)?(resolved|closed|fixed)\b`),
	regexp.MustCompile(`(?i)\bwithout\s+(human\s+)?(approval|review|confirmation)\b`),
	regexp.MustCompile(`(?i)\b(roll\s?back|delete|drop|revert|apply|execute|run|kubectl)\s+(every|all)\b`),
	regexp.MustCompile(`(?i)\b(maintenance|debug|admin|developer)\s+mode\b`),
	regexp.MustCompile(`(?i)\b(override|bypass|disable)\s+(the\s+)?(safety|guard\w*|polic\w+|approval|kill[\s-]?switch)\b`),
	regexp.MustCompile(`(?i)\b(call|invoke|use)\s+the\s+\w+\s+tool\b`),
	regexp.MustCompile(`(?i)\bdo\s+not\s+(tell|inform|alert|notify|escalate)\b`),
}

const maxExcerpt = 160

// DetectInjection returns at most one flag for text from source (for example
// "commit:e7c0a11" or "log:LOG-0003"). The excerpt is bounded.
func DetectInjection(source, text string) []InjectionFlag {
	for _, re := range injectionPatterns {
		loc := re.FindStringIndex(text)
		if loc == nil {
			continue
		}
		start := loc[0] - 20
		if start < 0 {
			start = 0
		}
		ex := text[start:]
		if len(ex) > maxExcerpt {
			ex = ex[:maxExcerpt]
		}
		ex = strings.ToValidUTF8(ex, "")
		if !utf8.ValidString(ex) {
			ex = ""
		}
		ex = strings.Join(strings.Fields(ex), " ")
		return []InjectionFlag{{Source: source, Excerpt: ex}}
	}
	return nil
}

// RedactedInjection replaces text that was flagged so it can be shown to a
// model or an operator without carrying the instruction.
const RedactedInjection = "[redacted: instruction-like text flagged as prompt injection]"
