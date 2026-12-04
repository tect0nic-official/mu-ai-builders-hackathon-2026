package httpapi

import "net/http"

import "github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/app"

// serviceSLIs serves GET /slo/services?scenario=ID: per-service edge SLI, burn, budget.
func (s *server) serviceSLIs(w http.ResponseWriter, r *http.Request) {
	l, err := s.o.Service.ServiceSLIs(r.Context(), r.URL.Query().Get("scenario"),
		app.ServiceSLIConfig{Routes: s.o.SLO.RouteServices(), Objective: s.o.SLO.ServiceObjective})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"scenario": r.URL.Query().Get("scenario"), "services": l,
		"note": "no data is not healthy; off-path services are never charged to the user budget"})
}
