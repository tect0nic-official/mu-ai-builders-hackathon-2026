package replay

import (
	"testing"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

func TestKeyIgnoresRecordIDsAndTracksContent(t *testing.T) {
	a := domain.Attribution{ObjectKind: "DestinationRule", ObjectName: "x", Field: "f", PreviousValue: "1", CurrentValue: "2", ChangeEvent: "REV-1", Evidence: []domain.Evidence{{ID: "CFG-1"}}}
	b := a
	b.ChangeEvent, b.Evidence = "RENAMED-9", []domain.Evidence{{ID: "ZZ-7"}}
	if InputsOf("A", a).Key() != InputsOf("A", b).Key() {
		t.Fatal("key depends on record ids")
	}
	b.CurrentValue = "3"
	if InputsOf("A", a).Key() == InputsOf("A", b).Key() || InputsOf("A", a).Key() == InputsOf("B", a).Key() {
		t.Fatal("key ignores content or scenario")
	}
}
