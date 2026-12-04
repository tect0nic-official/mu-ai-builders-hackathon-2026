package domain

import (
	"fmt"
	"strconv"
	"strings"
)

func pct(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

func titleMethod(m string) string {
	if m == "timeslices" {
		return "Timeslices"
	}
	return "Occurrences"
}

func availExpr(cfg CounterSLOConfig, w string) string {
	sel := fmt.Sprintf(`%s{reporter="destination",destination_service=%q`, cfg.RequestsName, cfg.Service)
	return fmt.Sprintf(`sum(rate(%s,response_code=~"5.."}[%s])) / sum(rate(%s}[%s]))`, sel, w, sel, w)
}

func merchantExpr(cfg CounterSLOConfig, w string) string {
	return fmt.Sprintf(`sum by (%[1]s) (rate(%[2]s{outcome=%[3]q}[%[4]s])) / sum by (%[1]s) (rate(%[2]s[%[4]s]))`, cfg.MerchantKey, cfg.MerchantName, cfg.MerchantErr, w)
}

func latencyExpr(cfg CounterSLOConfig, w string) string {
	b := fmt.Sprintf(`%s{reporter="destination",destination_service=%q`, cfg.LatencyName, cfg.Service)
	return fmt.Sprintf(`1 - sum(rate(%s,le="%s"}[%s])) / sum(rate(%s,le="+Inf"}[%s]))`, b, pct(cfg.LatencyThresholdMs), w, b, w)
}

// ExportOpenSLO renders OpenSLO v1 SLO documents (pure string building).
func ExportOpenSLO(cfg CounterSLOConfig) string {
	cfg.defaults()
	var b strings.Builder
	doc := func(name, display string, obj float64, good, total string) {
		b.WriteString("---\napiVersion: openslo/v1\nkind: SLO\nmetadata:\n  name: " + name + "\n  displayName: " + display + "\nspec:\n")
		b.WriteString("  service: " + cfg.Service + "\n  budgetingMethod: " + titleMethod(cfg.Method) + "\n")
		b.WriteString("  indicator:\n    metadata:\n      name: " + name + "-sli\n    spec:\n      ratioMetric:\n        counter: true\n")
		for _, m := range [][2]string{{"good", good}, {"total", total}} {
			b.WriteString("        " + m[0] + ":\n          metricSource:\n            type: Prometheus\n            spec:\n              query: '" + strings.ReplaceAll(m[1], "'", "''") + "'\n")
		}
		b.WriteString("  timeWindow:\n    - duration: 30d\n      isRolling: true\n  objectives:\n    - displayName: " + display + "\n      target: " + pct(obj) + "\n")
		if cfg.Method == "timeslices" {
			b.WriteString("      timeSliceTarget: " + pct(obj) + "\n      timeSliceWindow: 1m\n")
		}
	}
	sel := fmt.Sprintf(`%s{reporter="destination",destination_service=%q`, cfg.RequestsName, cfg.Service)
	doc(cfg.Service+"-availability", "Availability", cfg.Objective,
		fmt.Sprintf(`sum(rate(%s,response_code!~"5.."}[{{.window}}]))`, sel), fmt.Sprintf(`sum(rate(%s}[{{.window}}]))`, sel))
	if cfg.LatencyEnabled {
		lb := fmt.Sprintf(`%s{reporter="destination",destination_service=%q`, cfg.LatencyName, cfg.Service)
		doc(cfg.Service+"-latency", "Latency under "+pct(cfg.LatencyThresholdMs)+"ms", cfg.LatencyObjective,
			fmt.Sprintf(`sum(rate(%s,le="%s"}[{{.window}}]))`, lb, pct(cfg.LatencyThresholdMs)), fmt.Sprintf(`sum(rate(%s,le="+Inf"}[{{.window}}]))`, lb))
	}
	if cfg.MerchantEnabled {
		doc(cfg.Service+"-merchant", "Per-merchant success (group by "+cfg.MerchantKey+")", cfg.Objective,
			fmt.Sprintf(`sum by (%s) (rate(%s{outcome!=%q}[{{.window}}]))`, cfg.MerchantKey, cfg.MerchantName, cfg.MerchantErr),
			fmt.Sprintf(`sum by (%s) (rate(%s[{{.window}}]))`, cfg.MerchantKey, cfg.MerchantName))
	}
	return b.String()
}

// ExportPrometheus renders recording and multi-window alerting rules.
func ExportPrometheus(cfg CounterSLOConfig) string {
	cfg.defaults()
	var b strings.Builder
	b.WriteString("groups:\n")
	group := func(name string, obj float64, tiers []LadderTier, expr func(string) string, by, guard string) {
		budget := 1 - obj
		seen := map[string]bool{}
		b.WriteString("  - name: " + name + "\n    rules:\n")
		for _, t := range tiers {
			for _, w := range []string{FormatDuration(t.Long), FormatDuration(t.Short)} {
				if seen[w] {
					continue
				}
				seen[w] = true
				e := expr(w)
				if cfg.Method == "timeslices" {
					e = fmt.Sprintf("avg_over_time((%s > bool %s)[%s:1m])", expr("1m"), pct(budget), w)
				}
				b.WriteString("      - record: " + name + ":error_ratio:" + w + "\n        expr: " + e + "\n")
			}
		}
		for _, t := range tiers {
			lw, sw := FormatDuration(t.Long), FormatDuration(t.Short)
			f := pct(t.Factor * budget)
			cond := fmt.Sprintf("%s:error_ratio:%s > %s and %s:error_ratio:%s > %s", name, lw, f, name, sw, f)
			if guard != "" {
				cond = fmt.Sprintf("(%s) and %s", cond, strings.ReplaceAll(guard, "$W", sw))
			}
			fmt.Fprintf(&b, "      - alert: %sBurnTier%d\n        expr: %s\n        labels:\n          severity: %s\n          tier: \"%d\"\n", camel(name), t.Tier, cond, t.Action, t.Tier)
			if by != "" {
				b.WriteString("        annotations:\n          summary: burn ratio exceeded per " + by + "\n")
			}
		}
	}
	min := strconv.FormatInt(cfg.MinEvents, 10)
	group("slo_"+snake(cfg.Service)+"_availability", cfg.Objective, cfg.Tiers, func(w string) string { return availExpr(cfg, w) }, "",
		fmt.Sprintf(`sum(increase(%s{reporter="destination",destination_service=%q}[$W])) >= %s`, cfg.RequestsName, cfg.Service, min))
	if cfg.LatencyEnabled {
		group("slo_"+snake(cfg.Service)+"_latency", cfg.LatencyObjective, cfg.LatencyTiers, func(w string) string { return latencyExpr(cfg, w) }, "", "")
	}
	if cfg.MerchantEnabled {
		group("slo_"+snake(cfg.Service)+"_merchant", cfg.Objective, cfg.Tiers, func(w string) string { return merchantExpr(cfg, w) }, cfg.MerchantKey,
			fmt.Sprintf(`sum by (%s) (increase(%s[$W])) >= %s`, cfg.MerchantKey, cfg.MerchantName, min))
	}
	return b.String()
}

func snake(s string) string { return strings.NewReplacer("-", "_", ".", "_").Replace(s) }

func camel(s string) string {
	var b strings.Builder
	up := true
	for _, r := range s {
		if r == '_' || r == '-' {
			up = true
			continue
		}
		if up && r >= 'a' && r <= 'z' {
			r -= 32
		}
		up = false
		b.WriteRune(r)
	}
	return b.String()
}
