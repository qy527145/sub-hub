package api

import (
	"net/http"
	"strings"

	"subhub/internal/store"
)

type planInput struct {
	Name         string `json:"name"`
	PriceCents   int64  `json:"price_cents"`
	Currency     string `json:"currency"`
	QuotaBytes   int64  `json:"quota_bytes"`
	DurationDays int    `json:"duration_days"`
	ResetPeriod  string `json:"reset_period"`
	Description  string `json:"description"`
	Enabled      *bool  `json:"enabled"`
}

func (s *Server) validatePlanInput(w http.ResponseWriter, in *planInput, existing *store.Plan) *store.Plan {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		jsonError(w, http.StatusBadRequest, "套餐名称不能为空")
		return nil
	}
	if in.PriceCents < 0 {
		jsonError(w, http.StatusBadRequest, "价格不能为负数")
		return nil
	}
	if in.QuotaBytes < 0 {
		jsonError(w, http.StatusBadRequest, "额度不能为负数")
		return nil
	}
	if in.DurationDays < 0 || in.DurationDays > 3650 {
		jsonError(w, http.StatusBadRequest, "有效期需在 0-3650 天之间")
		return nil
	}
	if in.Currency == "" {
		in.Currency = s.store.GetSetting("currency", "CNY")
	}
	in.Currency = strings.ToUpper(strings.TrimSpace(in.Currency))
	if len(in.Currency) != 3 {
		jsonError(w, http.StatusBadRequest, "币种应为 3 位代码，如 CNY")
		return nil
	}
	if in.ResetPeriod == "" {
		in.ResetPeriod = "none"
	}
	if !validResetPeriod(in.ResetPeriod) {
		jsonError(w, http.StatusBadRequest, "重置周期无效")
		return nil
	}
	p := &store.Plan{
		Name:         in.Name,
		PriceCents:   in.PriceCents,
		Currency:     in.Currency,
		QuotaBytes:   in.QuotaBytes,
		DurationDays: in.DurationDays,
		ResetPeriod:  in.ResetPeriod,
		Description:  in.Description,
		Enabled:      true,
	}
	if in.Enabled != nil {
		p.Enabled = *in.Enabled
	}
	if existing != nil {
		p.ID = existing.ID
		if in.Enabled == nil {
			p.Enabled = existing.Enabled
		}
	}
	return p
}

func (s *Server) handleListPlans(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListPlans()
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleGetPlan(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		jsonError(w, http.StatusBadRequest, "无效的 ID")
		return
	}
	p, err := s.store.GetPlan(id)
	if err != nil {
		jsonError(w, http.StatusNotFound, "套餐不存在")
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleCreatePlan(w http.ResponseWriter, r *http.Request) {
	var in planInput
	if !readJSON(w, r, &in) {
		return
	}
	p := s.validatePlanInput(w, &in, nil)
	if p == nil {
		return
	}
	id, err := s.store.CreatePlan(p)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	created, _ := s.store.GetPlan(id)
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleUpdatePlan(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		jsonError(w, http.StatusBadRequest, "无效的 ID")
		return
	}
	existing, err := s.store.GetPlan(id)
	if err != nil {
		jsonError(w, http.StatusNotFound, "套餐不存在")
		return
	}
	var in planInput
	if !readJSON(w, r, &in) {
		return
	}
	p := s.validatePlanInput(w, &in, existing)
	if p == nil {
		return
	}
	if err := s.store.UpdatePlan(p); err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	updated, _ := s.store.GetPlan(id)
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeletePlan(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		jsonError(w, http.StatusBadRequest, "无效的 ID")
		return
	}
	if err := s.store.DeletePlan(id); err != nil {
		jsonError(w, http.StatusNotFound, "套餐不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleListOrders(w http.ResponseWriter, r *http.Request) {
	limit, offset := pageParams(r)
	page, err := s.store.ListOrders(limit, offset)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) handleUpdateOrder(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		jsonError(w, http.StatusBadRequest, "无效的 ID")
		return
	}
	var in struct {
		Status string `json:"status"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if err := s.store.UpdateOrderStatus(id, in.Status); err != nil {
		jsonError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
