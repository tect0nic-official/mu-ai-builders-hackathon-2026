package httpapi_test

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/storetest"
)

// reloaded runs scenario sc through the service on the chosen store and returns the incident as
// reloaded from that store (not the in-flight object), JSON-encoded.
func reloaded(t *testing.T, kind, sc string) (string, bool) {
	t.Helper()
	prev := storeKind
	storeKind = kind
	defer func() { storeKind = prev }()
	e := newEnv(t, nil)
	r := e.do("POST", "/scenarios/"+sc+"/run", "operator", e.key(), nil)
	if r.Code != 201 {
		return "", false
	}
	id := r.M["id"].(string)
	if _, err := e.svc.ProcessOutbox(context.Background(), 10); err != nil {
		t.Fatal(err)
	}
	inc, err := e.store.Incident(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	inc.CreatedAt, inc.UpdatedAt = inc.CreatedAt.UTC(), inc.UpdatedAt.UTC()
	b, _ := json.Marshal(inc)
	return string(b), true
}

// TestScenarioIncidentsReloadIdenticallyFromPostgres runs every scenario on both stores and requires
// the incident reloaded from Postgres to equal the in-memory one, so a field the adapter drops fails here.
func TestScenarioIncidentsReloadIdenticallyFromPostgres(t *testing.T) {
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Skip("postgres leg skipped: TEST_DATABASE_URL not set")
	}
	ran := 0
	for _, sc := range []string{"A", "B", "C", "D", "E", "F", "G", "H", "I", "J", "K", "L", "M", "N", "O", "P", "Q", "R"} {
		t.Run(sc, func(t *testing.T) {
			mem, ok := reloaded(t, storetest.Mem, sc)
			if !ok {
				t.Skip("scenario not runnable on the default fixtures")
			}
			ran++
			pg, _ := reloaded(t, storetest.PG, sc)
			if mem != pg {
				n := 0
				for n < len(mem) && n < len(pg) && mem[n] == pg[n] {
					n++
				}
				lo := max(n-100, 0)
				t.Errorf("postgres reload differs from memory at byte %d\n mem: ...%s\n  pg: ...%s", n, mem[lo:min(n+150, len(mem))], pg[lo:min(n+150, len(pg))])
			}
		})
	}
	if ran < 8 {
		t.Fatalf("only %d scenarios compared", ran)
	}
}
