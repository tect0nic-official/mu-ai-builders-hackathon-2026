package domain

import (
	"fmt"
	"strings"
)

// ComposeAdminSummary builds the deterministic plain-language summary shown to
// an admin when no model-authored one exists. It uses only measured fields and
// never returns an empty string.
func ComposeAdminSummary(i *Incident) string {
	if i == nil {
		return "An incident was recorded; details are still being collected."
	}
	var b strings.Builder
	svc := i.Service
	if svc == "" {
		svc = "a service"
	}
	if u := i.Indicator.UserVisible; u.Requests > 0 && u.Errors > 0 {
		fmt.Fprintf(&b, "%s is failing %.1f%% of user requests (%d of %d)", svc, u.ErrorRate*100, u.Errors, u.Requests)
		if i.Indicator.BurnRate > 0 {
			fmt.Fprintf(&b, ", using up its error budget %.1fx faster than allowed", i.Indicator.BurnRate)
		}
		b.WriteString(".")
	} else {
		fmt.Fprintf(&b, "%s has an open incident with no user-visible failures measured so far.", svc)
	}
	if i.Severity != "" {
		fmt.Fprintf(&b, " Severity is %s.", i.Severity)
	}
	a := i.Attribution
	switch {
	case a != nil && a.ObjectName != "" && a.Confidence != "insufficient_evidence":
		obj := a.ObjectName
		if a.ObjectKind != "" {
			obj = a.ObjectKind + "/" + obj
		}
		b.WriteString(" Most likely cause: a change to " + obj)
		if a.Field != "" {
			b.WriteString(" (" + a.Field)
			if a.PreviousValue != "" || a.CurrentValue != "" {
				b.WriteString(": " + a.PreviousValue + " -> " + a.CurrentValue)
			}
			b.WriteString(")")
		}
		b.WriteString(".")
		b.WriteString(" Next step: review the proposed fix and approve it if it looks right.")
	default:
		b.WriteString(" The cause is not confirmed yet. Next step: a person should review the evidence.")
	}
	if i.Status != "" {
		fmt.Fprintf(&b, " Current status: %s.", strings.ToLower(strings.ReplaceAll(string(i.Status), "_", " ")))
	}
	return b.String()
}
