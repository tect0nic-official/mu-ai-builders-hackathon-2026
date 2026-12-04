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

// EvaluateLadder applies the multi-window burn ladder. A tier fires only when
// BOTH long and short burn exceed the factor. A window whose data does not span
// its length is insufficient: its burn is nil and the tier cannot fire. Burn
// values are never invented.
func EvaluateLadder(tiers []LadderTier, objective float64, wins []WindowCount) []LadderResult {
	out := make([]LadderResult, 0, len(tiers))
	find := func(d time.Duration) (*float64, bool) {
		for _, w := range wins {
			if w.Window != d {
				continue
			}
			if w.Covered < w.Window || w.Requests == 0 {
				return nil, false
			}
			b, err := BurnRate(safeDiv(float64(w.Errors), float64(w.Requests)), objective)
			if err != nil {
				return nil, false
			}
			return &b, true
		}
		return nil, false
	}
	for _, t := range tiers {
		lb, lok := find(t.Long)
		sb, sok := find(t.Short)
		r := LadderResult{Tier: t.Tier, Factor: t.Factor, Long: FormatDuration(t.Long), Short: FormatDuration(t.Short), LongBurn: lb, ShortBurn: sb}
		r.InsufficientData = !lok || !sok
		r.Firing = lok && sok && *lb >= t.Factor && *sb >= t.Factor
		out = append(out, r)
	}
	return out
}
