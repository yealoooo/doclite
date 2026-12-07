package imageflow

import (
	"encoding/json"
	"net/http"
	"time"

	"doclite/server/internal/auth"
	"doclite/server/internal/platform/httpx"
)

// Handler 是处理流程的接口（requirements 5.14、第 8 节；读只要登录，存、改、删要菜单 image.flows）：
//
//	GET    /api/image-flows       → 200 {items: [Flow]}（预置的在前，其余按建的先后）
//	POST   /api/image-flows       {flow_name, steps, show_button?} → 201 Flow
//	PATCH  /api/image-flows/{id}  {flow_name?, steps?, show_button?, expected_updated_at} → 200 Flow
//	DELETE /api/image-flows/{id}  → 204
type Handler struct {
	svc *Service
}

// NewHandler 建 Handler。
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Routes 注册路由。
func (h *Handler) Routes(r *httpx.Router, g *auth.Gate) {
	manage := g.AnyMenu(auth.MenuImageFlows)
	r.Handle("GET /api/image-flows", g.Login(), h.list)
	r.Handle("POST /api/image-flows", manage, h.create)
	r.Handle("PATCH /api/image-flows/{id}", manage, h.update)
	r.Handle("DELETE /api/image-flows/{id}", manage, h.delete)
}

type listResponse struct {
	Items []Flow `json:"items"`
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) error {
	items, err := h.svc.List(r.Context())
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, listResponse{Items: items})
	return nil
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) error {
	var in CreateInput
	if err := httpx.ReadJSON(r, &in); err != nil {
		return err
	}
	f, err := h.svc.Create(r.Context(), auth.Current(r.Context()).UserID, in)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusCreated, f)
	return nil
}

type updateRequest struct {
	FlowName   *string         `json:"flow_name"`
	Steps      json.RawMessage `json:"steps"`
	ShowButton *bool           `json:"show_button"`
	// ExpectedUpdatedAt 是 RFC 3339 时间（原样传回读到的 updated_at），必填。
	ExpectedUpdatedAt *string `json:"expected_updated_at"`
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var req updateRequest
	if err := httpx.ReadJSON(r, &req); err != nil {
		return err
	}
	if req.ExpectedUpdatedAt == nil {
		return fieldError("expected_updated_at", "缺少 expected_updated_at（读到的 updated_at 原样传回）")
	}
	t, err := time.Parse(time.RFC3339Nano, *req.ExpectedUpdatedAt)
	if err != nil {
		return fieldError("expected_updated_at", "expected_updated_at 不是合法的时间（RFC 3339）")
	}
	f, err := h.svc.Update(r.Context(), auth.Current(r.Context()).UserID, id, UpdateInput{
		FlowName: req.FlowName, Steps: req.Steps, ShowButton: req.ShowButton, ExpectedUpdatedAt: t,
	})
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, f)
	return nil
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		return err
	}
	if err := h.svc.Delete(r.Context(), auth.Current(r.Context()).UserID, id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
