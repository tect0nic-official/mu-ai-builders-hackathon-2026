package app

import (
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// reviewQuestion is the single question a NEEDS_REVIEW incident asks (about the latest change).
func reviewQuestion(changes []ports.Change) string {
	l := make([]domain.AttrChange, 0, len(changes))
	for _, c := range changes {
		l = append(l, domain.AttrChange{ID: c.ID, Field: c.Field, Previous: c.PreviousValue, Current: c.CurrentValue, At: c.At})
	}
	return domain.ReviewQuestionFor(l)
}
