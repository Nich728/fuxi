package learner

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Nich728/fuxi/internal/platform/httpx"
	"github.com/Nich728/fuxi/internal/platform/principal"
)

// The vocabulary check endpoints (SYSTEM_DESIGN §9.8). Each returns a
// PlacementView. {id} is a check's id; another user's is a 404.

// startCheck: POST /placement/sessions {"id", "self_report"} → 201.
func (h *Handler) startCheck(w http.ResponseWriter, r *http.Request) {
	p, _ := principal.From(r.Context())
	var body struct {
		ID         uuid.UUID `json:"id"`
		SelfReport string    `json:"self_report"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	v, err := h.svc.StartCheck(r.Context(), p.UserID, body.ID, body.SelfReport)
	h.reply(w, r, http.StatusCreated, v, err)
}

// check: GET /placement/sessions/{id}.
func (h *Handler) check(w http.ResponseWriter, r *http.Request) {
	p, _ := principal.From(r.Context())
	id, ok := checkParam(w, r)
	if !ok {
		return
	}
	v, err := h.svc.CheckView(r.Context(), p.UserID, id)
	h.reply(w, r, http.StatusOK, v, err)
}

// submitScreen: POST /placement/sessions/{id}/screens/{n} {"tapped": [slot…]}.
func (h *Handler) submitScreen(w http.ResponseWriter, r *http.Request) {
	p, _ := principal.From(r.Context())
	id, ok := checkParam(w, r)
	if !ok {
		return
	}
	n, ok := numParam(w, r, "n")
	if !ok {
		return
	}
	var body struct {
		Tapped []int `json:"tapped"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	v, err := h.svc.SubmitScreen(r.Context(), p.UserID, id, n, body.Tapped)
	h.reply(w, r, http.StatusOK, v, err)
}

// answerQuestion: POST /placement/sessions/{id}/questions/{seq} {"choice": 0–3 | null}.
func (h *Handler) answerQuestion(w http.ResponseWriter, r *http.Request) {
	p, _ := principal.From(r.Context())
	id, ok := checkParam(w, r)
	if !ok {
		return
	}
	seq, ok := numParam(w, r, "seq")
	if !ok {
		return
	}
	var body struct {
		Choice *int `json:"choice"` // null is "Not sure"
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	v, err := h.svc.AnswerQuestion(r.Context(), p.UserID, id, seq, body.Choice)
	h.reply(w, r, http.StatusOK, v, err)
}

// finishCheck: POST /placement/sessions/{id}/finish.
func (h *Handler) finishCheck(w http.ResponseWriter, r *http.Request) {
	p, _ := principal.From(r.Context())
	if id, ok := checkParam(w, r); ok {
		v, err := h.svc.FinishCheck(r.Context(), p.UserID, id)
		h.reply(w, r, http.StatusOK, v, err)
	}
}

// sharpenCheck: POST /placement/sessions/{id}/sharpen.
func (h *Handler) sharpenCheck(w http.ResponseWriter, r *http.Request) {
	p, _ := principal.From(r.Context())
	if id, ok := checkParam(w, r); ok {
		v, err := h.svc.SharpenCheck(r.Context(), p.UserID, id)
		h.reply(w, r, http.StatusOK, v, err)
	}
}

// applyCheck: POST /placement/sessions/{id}/apply {"mode": "mark_known"}.
func (h *Handler) applyCheck(w http.ResponseWriter, r *http.Request) {
	p, _ := principal.From(r.Context())
	id, ok := checkParam(w, r)
	if !ok {
		return
	}
	var body struct {
		Mode string `json:"mode"`
	}
	if !httpx.DecodeJSON(w, r, &body) {
		return
	}
	v, err := h.svc.ApplyCheck(r.Context(), p.UserID, id, body.Mode)
	h.reply(w, r, http.StatusOK, v, err)
}

func (h *Handler) reply(w http.ResponseWriter, r *http.Request, status int, v *PlacementView, err error) {
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, status, v)
}

func checkParam(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteProblem(w, http.StatusNotFound, "not found")
		return uuid.Nil, false
	}
	return id, true
}

func numParam(w http.ResponseWriter, r *http.Request, name string) (int, bool) {
	n, err := strconv.Atoi(chi.URLParam(r, name))
	if err != nil || n < 1 || n > 1000 {
		httpx.WriteProblem(w, http.StatusNotFound, "not found")
		return 0, false
	}
	return n, true
}
