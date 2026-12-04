package domain_test

import (
	"testing"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

func TestMerge3(t *testing.T) {
	for _, c := range []struct {
		base, ours, theirs, want string
		kind                     domain.MergeKind
	}{
		{"40", "40", "50", "50", domain.MergeClean},
		{"40", "50", "50", "50", domain.MergeNoop},
		{"40", "77", "50", "77", domain.MergeConflict},
		{"", "", "", "", domain.MergeNoop},
	} {
		if got, k := domain.Merge3(c.base, c.ours, c.theirs); got != c.want || k != c.kind {
			t.Fatalf("%+v: %q %s", c, got, k)
		}
	}
}

func TestSyncWindow(t *testing.T) {
	w := domain.SyncWindow{Name: "n", Schedule: "0 1 * * *", Duration: 3 * time.Hour, Timezone: "Asia/Dhaka"}
	if err := w.Validate(); err != nil {
		t.Fatal(err)
	}
	dhaka := time.FixedZone("BDT", 6*3600)
	for _, c := range []struct {
		at   time.Time
		want bool
	}{
		{time.Date(2026, 12, 3, 1, 55, 0, 0, dhaka), true},
		{time.Date(2026, 12, 3, 0, 59, 0, 0, dhaka), false},
		{time.Date(2026, 12, 3, 4, 0, 0, 0, dhaka), false},
		{time.Date(2026, 12, 2, 19, 30, 0, 0, time.UTC), true}, // 01:30 Dhaka
	} {
		if got := w.Active(c.at); got != c.want {
			t.Fatalf("%v: %v", c.at, got)
		}
	}
	over := domain.SyncWindow{Name: "o", Schedule: "30 23 * * *", Duration: 2 * time.Hour, Timezone: "UTC"} // crosses midnight
	if !over.Active(time.Date(2026, 12, 4, 0, 30, 0, 0, time.UTC)) {
		t.Fatal("window crossing midnight")
	}
	for _, bad := range []domain.SyncWindow{{Name: "x", Schedule: "* * * * *", Duration: time.Hour}, {Name: "x", Schedule: "0 1 * * *"}, {Name: "x", Schedule: "0 1 * * *", Duration: time.Hour, Timezone: "Nope/Zone"}} {
		if bad.Validate() == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	if _, ok := domain.ActiveSyncWindow(nil, time.Now()); ok {
		t.Fatal("no windows")
	}
}
