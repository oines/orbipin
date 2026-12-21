package api

import (
	"net/http"

	"github.com/orbipin/orbipin/server/internal/apperr"
)

// Accept only a catalog selection, never executable input from the request.
func (srv *Server) handleInstallExample(w http.ResponseWriter, r *http.Request, _ *authInfo) {
	var body map[string]any
	if err := decodeJSON(r, &body); err != nil {
		srv.writeErr(w, err)
		return
	}
	language, _ := body["language"].(string)
	if len(body) != 1 || language == "" {
		srv.writeErr(w, apperr.BadRequest("invalid_language", "expected only a language field"))
		return
	}
	result, err := srv.svc.InstallExample(r.PathValue("id"), language)
	if err != nil {
		srv.svc.Store.ObserveRequest("example_failed")
		srv.writeErr(w, err)
		return
	}
	if result.JobID == "" {
		srv.writeJSON(w, http.StatusOK, map[string]string{"programId": result.ProgramID})
		return
	}
	recordJobs(w, result.JobID)
	srv.writeJSON(w, http.StatusAccepted, map[string]string{"programId": result.ProgramID, "jobId": result.JobID})
}
