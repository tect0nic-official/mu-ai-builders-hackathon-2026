package httpapi

import "net/http"

func (s *server) saga(w http.ResponseWriter, r *http.Request) {
	sg, err := s.o.Service.Saga(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, 200, sg)
}
