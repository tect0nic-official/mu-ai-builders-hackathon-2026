package app

import (
	"testing"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

func TestNormalizeFillsAdminSummary(t *testing.T) {
	n := normalize(domain.Incident{Service: "x", Attribution: &domain.Attribution{}})
	if n.Attribution.AdminSummary == "" {
		t.Fatal("empty")
	}
	n = normalize(domain.Incident{Attribution: &domain.Attribution{AdminSummary: "kept"}})
	if n.Attribution.AdminSummary != "kept" {
		t.Fatal("overwritten")
	}
}
