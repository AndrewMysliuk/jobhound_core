package debughttp

import (
	"net/http"

	"github.com/andrewmysliuk/jobhound_core/internal/platform/logging"
)

func (h *HTTPHandler) postArbeitnow(w http.ResponseWriter, r *http.Request) {
	logH := logging.EnrichWithContext(r.Context(), h.log.With().Str(logging.FieldHandler, "postArbeitnow").Logger())
	runCollectorDebug(w, r, logH, h.arbeitnow, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, h.arbeitnowConcrete)
}
