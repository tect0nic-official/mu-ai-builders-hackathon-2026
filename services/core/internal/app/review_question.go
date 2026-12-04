package app

import (
	"strings"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// reviewQuestion is the single question a NEEDS_REVIEW incident asks (about the latest change).
func reviewQuestion(changes []ports.Change, att *domain.Attribution) string {
	l := make([]domain.AttrChange, 0, len(changes))
	for _, c := range changes {
		l = append(l, domain.AttrChange{ID: c.ID, Field: c.Field, Previous: c.PreviousValue, Current: c.CurrentValue, At: c.At})
	}
	var ruled, syms []string
	if att != nil {
		for _, r := range att.RuledOut {
			if id, _, ok := strings.Cut(r.Candidate, " "); ok {
				ruled = append(ruled, id)
			}
		}
		if _, rest, ok := strings.Cut(att.Narrative, "Observed symptoms: "); ok {
			if list, _, _ := strings.Cut(rest, "."); list != "" && list != "none" {
				for _, n := range strings.Split(list, ",") {
					syms = append(syms, strings.TrimSpace(n))
				}
			}
		}
	}
	return domain.ReviewQuestionFor(l, ruled, syms)
}
