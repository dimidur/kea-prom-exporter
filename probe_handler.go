package main

// Serving one of several targets by the name a request gives.
//
// One reason to change: how a request chooses a target.

import (
	"log/slog"
	"net/http"
)

// targetParameter is the query parameter that names a target.
const targetParameter = "target"

// The refusals of a request that chooses no target. Neither repeats the
// request nor says which targets there are.
const (
	refusalNotOneTarget  = "the target parameter must be given once, and not be empty"
	refusalUnknownTarget = "no such target"
)

// probeHandler passes a request on to the handler of the target its target
// parameter names. The targets are fixed, and the parameter only picks one of
// them. A request that does not give one non-empty name is refused with 400,
// and one that gives a name no target has with 404.
type probeHandler struct {
	targets map[targetName]http.Handler
	log     *slog.Logger
}

// newProbeHandler returns the probeHandler of targets, logging refusals to
// logger.
func newProbeHandler(targets map[targetName]http.Handler, logger *slog.Logger) *probeHandler {
	return &probeHandler{targets: targets, log: logger}
}

// ServeHTTP answers r as its target does, or refuses it.
func (h *probeHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	names := r.URL.Query()[targetParameter]
	if len(names) != 1 || names[0] == "" {
		h.refuse(w, http.StatusBadRequest, refusalNotOneTarget)
		return
	}
	handler, ok := h.targets[targetName(names[0])]
	if !ok {
		h.refuse(w, http.StatusNotFound, refusalUnknownTarget)
		return
	}
	handler.ServeHTTP(w, r)
}

// refuse answers with status and reason, and logs the reason.
func (h *probeHandler) refuse(w http.ResponseWriter, status int, reason string) {
	h.log.Debug("probe refused", "status", status, "reason", reason)
	http.Error(w, reason, status)
}
