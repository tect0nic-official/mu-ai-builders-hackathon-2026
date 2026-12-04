package memstore

import (
	"context"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

func lastSLO(l []domain.SLOSettings) (domain.SLOSettings, bool) {
	if len(l) == 0 {
		return domain.SLOSettings{}, false
	}
	return l[len(l)-1], true
}

// ActiveSLO returns the highest stored SLO version, if any.
func (st *Store) ActiveSLO(ctx context.Context) (domain.SLOSettings, bool, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	s, ok := lastSLO(st.s.slo)
	return s, ok, nil
}

func (t *tx) ActiveSLO() (domain.SLOSettings, bool, error) {
	if s, ok := lastSLO(t.slo); ok {
		return s, true, nil
	}
	s, ok := lastSLO(t.base.slo)
	return s, ok, nil
}

func (t *tx) SetSLO(s domain.SLOSettings) (int, error) {
	prev, _, _ := t.ActiveSLO()
	s.Version = prev.Version + 1
	s.UpdatedAt = t.clock.Now()
	t.slo = append(t.slo, s)
	return s.Version, nil
}
