package telemetry

import (
	"net/http/httptest"
	"strings"
	"testing"
)

const tp = "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"

func TestDiagnoseFaults(t *testing.T) {
	if f := DiagnoseFaults(FaultInput{Traceparent: tp, SpansStarted: 10, SpansExported: 10, MinExportRatio: .5, ExemplarsPresent: true}); len(f) != 0 {
		t.Fatalf("healthy: %v", f)
	}
	f := DiagnoseFaults(FaultInput{Traceparent: "garbage", SpansStarted: 10, SpansExported: 1, MinExportRatio: .5})
	if strings.Join(f, ",") != "missing_traceparent,sampler_drop,exemplar_missing" {
		t.Fatalf("got %v", f)
	}
	if f := DiagnoseFaults(FaultInput{Traceparent: tp, ExemplarsPresent: true}); len(f) != 0 {
		t.Fatalf("zero traffic: %v", f)
	}
}

func TestFaultCheckHandler(t *testing.T) {
	h := FaultCheckHandler(func() FaultInput { return FaultInput{ExemplarsPresent: true} })
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if !strings.Contains(w.Body.String(), "missing_traceparent") || !strings.Contains(w.Body.String(), `"ok":false`) {
		t.Fatal(w.Body.String())
	}
}
