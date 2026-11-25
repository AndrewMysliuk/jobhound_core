package debughttp

import (
	"net/http"

	"github.com/andrewmysliuk/jobhound_core/internal/platform/logging"
)

// postRemoteOK runs the remoteok collector. The source has no query axis, so the POST
// body "q" is ignored and only "limit" truncates the single-GET feed.
func (h *HTTPHandler) postRemoteOK(w http.ResponseWriter, r *http.Request) {
	logH := logging.EnrichWithContext(r.Context(), h.log.With().Str(logging.FieldHandler, "postRemoteOK").Logger())
	runCollectorDebug(w, r, logH, h.remoteOK, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
}
