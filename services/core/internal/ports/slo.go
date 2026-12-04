package ports

import (
	"context"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

// SLOStore persists the live SLO settings so every API replica agrees (optional store capability).
// Settings are append-only; the highest version is active. found=false means "use the config file".
type SLOStore interface {
	ActiveSLO(ctx context.Context) (s domain.SLOSettings, found bool, err error)
}

// SLOTx is the transactional half: read the active row and append a new version.
// SetSLO returns the assigned version (previous max + 1).
type SLOTx interface {
	ActiveSLO() (s domain.SLOSettings, found bool, err error)
	SetSLO(s domain.SLOSettings) (version int, err error)
}
