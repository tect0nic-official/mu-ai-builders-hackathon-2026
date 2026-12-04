package config

import (
	"errors"
	"os"
	"time"

	_ "time/tzdata" // sync-window timezones must resolve in minimal containers

	"gopkg.in/yaml.v3"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

// Saga is config/saga.yaml.
type Saga struct {
	Saga struct {
		VerifyWindow Duration `yaml:"verify_window"`
		SyncInterval Duration `yaml:"sync_interval"`
		SyncWindows  []struct {
			Name     string   `yaml:"name"`
			Schedule string   `yaml:"schedule"`
			Duration Duration `yaml:"duration"`
			Timezone string   `yaml:"timezone"`
		} `yaml:"sync_windows"`
	} `yaml:"saga"`
}

// LoadSaga reads path; a missing file yields the defaults (15m verification, no windows).
func LoadSaga(path string) (*Saga, error) {
	var s Saga
	b, err := os.ReadFile(path) //nolint:gosec // operator-supplied config path
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.Saga.VerifyWindow = Duration(15 * time.Minute)
			return &s, nil
		}
		return nil, err
	}
	if err := yaml.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	if s.Saga.VerifyWindow == 0 {
		s.Saga.VerifyWindow = Duration(15 * time.Minute)
	}
	for _, w := range s.SyncWindows() {
		if err := w.Validate(); err != nil {
			return nil, err
		}
	}
	return &s, nil
}

func (s *Saga) SyncWindows() []domain.SyncWindow {
	var out []domain.SyncWindow
	for _, w := range s.Saga.SyncWindows {
		out = append(out, domain.SyncWindow{Name: w.Name, Schedule: w.Schedule, Duration: time.Duration(w.Duration), Timezone: w.Timezone})
	}
	return out
}

func (s *Saga) VerifyWindow() time.Duration { return time.Duration(s.Saga.VerifyWindow) }
func (s *Saga) SyncInterval() time.Duration { return time.Duration(s.Saga.SyncInterval) }
