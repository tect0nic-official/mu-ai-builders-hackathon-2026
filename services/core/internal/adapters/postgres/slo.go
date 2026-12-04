package postgres

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

type ladderRow struct {
	Tier   int     `json:"tier"`
	Long   string  `json:"long"`
	Short  string  `json:"short"`
	Factor float64 `json:"factor"`
	Action string  `json:"action"`
}

const sloCols = `version, objective, window_days, ladder, updated_by, updated_at`

type rowScanner interface{ Scan(dest ...any) error }

func scanSLO(r rowScanner) (domain.SLOSettings, bool, error) {
	var s domain.SLOSettings
	var raw []byte
	if err := r.Scan(&s.Version, &s.Objective, &s.WindowDays, &raw, &s.UpdatedBy, &s.UpdatedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return s, false, nil
		}
		return s, false, err
	}
	var rows []ladderRow
	if err := json.Unmarshal(raw, &rows); err != nil {
		return s, false, err
	}
	for _, l := range rows {
		long, _ := domain.ParseWindow(l.Long)
		short, _ := domain.ParseWindow(l.Short)
		s.Ladder = append(s.Ladder, domain.LadderTier{Tier: l.Tier, Long: long, Short: short, Factor: l.Factor, Action: l.Action})
	}
	return s, true, nil
}

// ActiveSLO returns the highest stored SLO version, if any.
func (s *Store) ActiveSLO(ctx context.Context) (domain.SLOSettings, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	return scanSLO(s.pool.QueryRow(ctx, `SELECT `+sloCols+` FROM slo_settings ORDER BY version DESC LIMIT 1`))
}

func (t *tx) ActiveSLO() (domain.SLOSettings, bool, error) {
	return scanSLO(t.tx.QueryRow(t.ctx, `SELECT `+sloCols+` FROM slo_settings ORDER BY version DESC LIMIT 1`))
}

// SetSLO appends the next version. Callers hold LockGlobal("slo"), so max+1 cannot race.
func (t *tx) SetSLO(s domain.SLOSettings) (int, error) {
	rows := make([]ladderRow, 0, len(s.Ladder))
	for _, l := range s.Ladder {
		rows = append(rows, ladderRow{Tier: l.Tier, Long: domain.FormatDuration(l.Long), Short: domain.FormatDuration(l.Short), Factor: l.Factor, Action: l.Action})
	}
	b, _ := json.Marshal(rows)
	var v int
	err := t.tx.QueryRow(t.ctx, `INSERT INTO slo_settings (version, objective, window_days, ladder, updated_by, updated_at)
	 VALUES ((SELECT coalesce(max(version),0)+1 FROM slo_settings), $1,$2,$3,$4,$5) RETURNING version`,
		s.Objective, s.WindowDays, b, s.UpdatedBy, t.clock.Now().UTC()).Scan(&v)
	return v, err
}
