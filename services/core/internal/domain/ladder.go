package domain

import "time"

// FormatDuration renders config durations the way the config spells them (5m, 1h, 1d).
func FormatDuration(d time.Duration) string {
	switch {
	case d >= 24*time.Hour && d%(24*time.Hour) == 0:
		return itoa(int64(d/(24*time.Hour))) + "d"
	case d >= time.Hour && d%time.Hour == 0:
		return itoa(int64(d/time.Hour)) + "h"
	case d >= time.Minute && d%time.Minute == 0:
		return itoa(int64(d/time.Minute)) + "m"
	}
	return d.String()
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// LadderAssumption modes: what to do when a window is longer than the data
// (statement errata 5, lines 1436-1437 of the problem statement: "A 5-minute
// fixture has no long window; with a clean prior 55 min the 1h burn is 11.8x
// (< 14.4x). State the assumption used."). Config key ladder.long_window_assumption.
//
//	strict      a window not spanned by data is insufficient; its tier cannot fire.
//	sustained   the observed error rate is assumed to have held for the whole window
//	            ("page at 14.4x sustained", statement line 1161). Burn equals the observed
//	            burn; the tier is marked assumed. Default: a 142x incident clears every tier
//	            (statement line 500).
//	clean_prior the unobserved part of the window is assumed clean at the observed request
//	            rate: errors / (requests * window/covered). Gives the errata-5 11.8x for A.
const (
	AssumeStrict     = "strict"
	AssumeSustained  = "sustained"
	AssumeCleanPrior = "clean_prior"
)

// ValidAssumption reports whether m is a known mode.
func ValidAssumption(m string) bool {
	return m == AssumeStrict || m == AssumeSustained || m == AssumeCleanPrior
}

// AssumptionNote is the human-readable statement of the assumption in force.
func AssumptionNote(mode string) string {
	switch mode {
	case AssumeSustained:
		return "windows longer than the data assume the observed error rate was sustained across the whole window"
	case AssumeCleanPrior:
		return "windows longer than the data assume the unobserved part was clean at the observed request rate"
	}
	return "windows longer than the data are insufficient_data; no burn is invented"
}

// EvaluateLadder applies the multi-window burn ladder (statement lines 489-500). A tier
// fires only when BOTH long and short burn reach the factor. A window not spanned by data
// is handled per the assumption mode; with "strict" (or empty) it is insufficient and the
// tier cannot fire. Burn values are never invented beyond the stated assumption.
func EvaluateLadder(tiers []LadderTier, objective float64, wins []WindowCount, assume string) []LadderResult {
	out := make([]LadderResult, 0, len(tiers))
	find := func(d time.Duration) (*float64, bool, bool) {
		for _, w := range wins {
			if w.Window != d {
				continue
			}
			if w.Requests == 0 || w.Covered <= 0 {
				return nil, false, false
			}
			rate := safeDiv(float64(w.Errors), float64(w.Requests))
			assumed := w.Covered < w.Window
			if assumed {
				switch assume {
				case AssumeSustained:
				case AssumeCleanPrior:
					rate *= float64(w.Covered) / float64(w.Window)
				default:
					return nil, false, false
				}
			}
			b, err := BurnRate(rate, objective)
			if err != nil {
				return nil, false, false
			}
			return &b, true, assumed
		}
		return nil, false, false
	}
	for _, t := range tiers {
		lb, lok, la := find(t.Long)
		sb, sok, sa := find(t.Short)
		r := LadderResult{Tier: t.Tier, Factor: t.Factor, Action: t.Action, Long: FormatDuration(t.Long), Short: FormatDuration(t.Short), LongBurn: lb, ShortBurn: sb,
			LongAssumed: la, ShortAssumed: sa}
		r.InsufficientData = !lok || !sok
		r.Firing = lok && sok && *lb >= t.Factor && *sb >= t.Factor
		out = append(out, r)
	}
	return out
}

// PageFiring reports the lowest-numbered firing tier whose action is "page"
// (an empty action counts as page, matching the statement's all-four-page note, line 1163).
func PageFiring(ladder []LadderResult) (LadderResult, bool) {
	for _, r := range ladder {
		if r.Firing && (r.Action == "" || r.Action == "page") {
			return r, true
		}
	}
	return LadderResult{}, false
}
