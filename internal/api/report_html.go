package api

import (
	"fmt"
	"net/http"

	crestloadreport "crestload/internal/report"
)

// handleReportHTML serves the self-contained report document.
func (s *Server) handleReportHTML(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	report, err := s.opts.Manager.Report(id)
	if err != nil {
		writeRunError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", id+".html"))
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(crestloadreport.HTML(report)); err != nil {
		s.log.Warn("write report html", "run_id", id, "error", err)
	}
}
