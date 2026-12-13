package reminders

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Nich728/fuxi/internal/platform/httpx"
	"github.com/Nich728/fuxi/internal/platform/principal"
)

// Handler serves the reminder endpoints (SYSTEM_DESIGN §10).
type Handler struct {
	svc *Service
	log *slog.Logger
}

// NewHandler returns a Handler.
func NewHandler(svc *Service, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// Routes mounts the endpoints. They must sit behind the identity middleware.
// {id} is the device's subscription id (a client-generated UUIDv7).
func (h *Handler) Routes(r chi.Router) {
	r.Get("/push/key", h.key)
	r.Get("/push/subscriptions/{id}", h.get)
	r.Put("/push/subscriptions/{id}", h.save)
	r.Delete("/push/subscriptions/{id}", h.delete)
	r.Post("/push/subscriptions/{id}/test", h.test)
}

// key: GET /push/key → {"public_key": "..."}, or 503 when reminders are off.
func (h *Handler) key(w http.ResponseWriter, r *http.Request) {
	k, err := h.svc.PublicKey()
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"public_key": k})
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	p, _ := principal.From(r.Context())
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	sub, err := h.svc.Get(r.Context(), p.UserID, id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, sub)
}

// save: PUT /push/subscriptions/{id} {"endpoint", "keys": {"p256dh", "auth"}, "remind_at": "20:00"}.
func (h *Handler) save(w http.ResponseWriter, r *http.Request) {
	p, _ := principal.From(r.Context())
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	var in Input
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	sub, err := h.svc.Save(r.Context(), p.UserID, id, in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, sub)
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
	p, _ := principal.From(r.Context())
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	if err := h.svc.Delete(r.Context(), p.UserID, id); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// test: POST /push/subscriptions/{id}/test sends a notification now.
func (h *Handler) test(w http.ResponseWriter, r *http.Request) {
	p, _ := principal.From(r.Context())
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	if err := h.svc.Test(r.Context(), p.UserID, id); err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrDisabled) {
			h.fail(w, r, err)
			return
		}
		// The push service refused or couldn't be reached.
		h.log.Warn("test notification failed", "err", err)
		httpx.WriteProblem(w, http.StatusBadGateway, "the push service didn't accept the notification")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func idParam(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteProblem(w, http.StatusNotFound, "not found")
		return uuid.Nil, false
	}
	return id, true
}

func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		httpx.WriteProblem(w, http.StatusNotFound, "not found")
	case errors.Is(err, ErrInvalid):
		httpx.WriteProblem(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, ErrDisabled):
		httpx.WriteProblem(w, http.StatusServiceUnavailable, err.Error())
	default:
		h.log.Error("reminders request failed", "route", chi.RouteContext(r.Context()).RoutePattern(), "err", err)
		httpx.WriteProblem(w, http.StatusInternalServerError, "")
	}
}
