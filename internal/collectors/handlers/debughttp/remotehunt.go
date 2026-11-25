package debughttp

import (
	"net/http"

	"github.com/andrewmysliuk/jobhound_core/internal/platform/logging"
)

// postRemotehunt runs the remotehunt collector. The POST body "q" is the lane slug;
// an empty q runs the default lane and a slug outside the allow-list is a fetch error.
func (h *HTTPHandler) postRemotehunt(w http.ResponseWriter, r *http.Request) {
	logH := logging.EnrichWithContext(r.Context(), h.log.With().Str(logging.FieldHandler, "postRemotehunt").Logger())
	runCollectorDebug(w, r, logH, h.remotehunt, nil, nil, nil, nil, nil, nil, nil, nil, nil, h.remotehuntConcrete, nil, nil)
}
