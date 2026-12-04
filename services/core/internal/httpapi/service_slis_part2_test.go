package httpapi_test

import "testing"

func serviceRows(t *testing.T, e *env, sc string) map[string]map[string]any {
	t.Helper()
	m := e.expect(e.do("GET", "/slo/services?scenario="+sc, "viewer", "", nil), 200, "").M
	by := map[string]map[string]any{}
	for _, x := range m["services"].([]any) {
		r := x.(map[string]any)
		by[r["service"].(string)] = r
	}
	return by
}

func TestPartIIServicesCounterDerived(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		by := serviceRows(t, e, "I")
		if len(by) == 0 {
			t.Fatal("Part II services empty")
		}
		for n, r := range by {
			if r["source"] != "counter" {
				t.Fatalf("%s source %v", n, r["source"])
			}
			if s, ok := r["sli"].(float64); ok && (s < 0 || s > 1) {
				t.Fatalf("%s sli %v", n, s)
			}
		}
		if pay := by["payments-api"]; pay == nil || fnum(t, pay, "requests") <= 0 {
			t.Fatalf("payments-api %v", pay)
		}
	})
}

func TestPartIServicesStayEdge(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		by := serviceRows(t, e, "A")
		if len(by) == 0 || by["payments-api"]["status"] != "page" {
			t.Fatalf("A rows %v", by)
		}
		for n, r := range by {
			if r["source"] == "counter" {
				t.Fatalf("%s tagged counter", n)
			}
		}
	})
}
