package debughttp

import (
	"net/http"

	"github.com/andrewmysliuk/jobhound_core/internal/platform/logging"
)

func (h *HTTPHandler) postEchojobs(w http.ResponseWriter, r *http.Request) {
	logH := logging.EnrichWithContext(r.Context(), h.log.With().Str(logging.FieldHandler, "postEchojobs").Logger())
	runCollectorDebug(w, r, logH, h.echojobs, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, h.echojobsConcrete, nil)
}
