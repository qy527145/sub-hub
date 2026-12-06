package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"subhub/internal/store"
)

type recipientInput struct {
	ProfileID   int64  `json:"profile_id"`
	Name        string `json:"name"`
	Enabled     *bool  `json:"enabled"`
	QuotaBytes  int64  `json:"quota_bytes"`
	ResetPeriod string `json:"reset_period"`
	ExpiresAt   string `json:"expires_at"`
	Note        string `json:"note"`
	PlanID      *int64 `json:"plan_id"`
}

type recipientView struct {
	store.Recipient
	Status       string  `json:"status"`
	UsagePercent float64 `json:"usage_percent"`
	SubURL       string  `json:"sub_url"`
	ReportURL    string  `json:"report_url"`
}

func (s *Server) recipientView(r *http.Request, rec *store.Recipient) recipientView {
	now := time.Now()
	status := "active"
	switch {
	case !rec.Enabled:
		status = "disabled"
	case rec.Expired(now):
		status = "expired"
	case rec.QuotaExceeded():
		status = "quota_exceeded"
	}
	percent := 0.0
	if rec.QuotaBytes > 0 {
		percent = float64(rec.UsedBytes) / float64(rec.QuotaBytes) * 100
		if percent > 100 {
			percent = 100
		}
	}
	return recipientView{
		Recipient:    *rec,
		Status:       status,
		UsagePercent: percent,
		SubURL:       s.subURL(r, rec.Token),
		ReportURL:    s.baseURL(r) + "/api/v1/traffic/report",
	}
}

// normalizeRecipient rolls the quota window over if needed before the status
// is calculated or the subscription is served.
func (s *Server) normalizeRecipient(rec *store.Recipient) *store.Recipient {
	if rec == nil || !rec.ResetDue(time.Now()) {
		return rec
	}
	now := time.Now()
	if err := s.store.ResetRecipientTraffic(rec.ID); err != nil {
		return rec
	}
	rec.UsedBytes = 0
	rec.LastResetAt = now
	return rec
}

func (s *Server) handleListRecipients(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListRecipients()
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]recipientView, 0, len(items))
	for i := range items {
		rec := s.normalizeRecipient(&items[i])
		out = append(out, s.recipientView(r, rec))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "now": time.Now().UTC()})
}

func (s *Server) handleGetRecipient(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		jsonError(w, http.StatusBadRequest, "无效的 ID")
		return
	}
	rec, err := s.store.GetRecipient(id)
	if err != nil {
		jsonError(w, http.StatusNotFound, "接收者不存在")
		return
	}
	rec = s.normalizeRecipient(rec)
	writeJSON(w, http.StatusOK, s.recipientView(r, rec))
}

func validResetPeriod(p string) bool {
	switch p {
	case "", "none", "daily", "weekly", "monthly":
		return true
	}
	return false
}

func parseExpiry(raw string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	layouts := []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02"}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, raw); err == nil {
			t = t.UTC()
			if layout == "2006-01-02" {
				t = t.Add(24*time.Hour - time.Second)
			}
			return &t, nil
		}
	}
	return nil, strconv.ErrSyntax
}

func (s *Server) validateRecipientInput(w http.ResponseWriter, in *recipientInput, existing *store.Recipient) *store.Recipient {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		jsonError(w, http.StatusBadRequest, "接收者名称不能为空")
		return nil
	}
	if len(in.Name) > 120 {
		jsonError(w, http.StatusBadRequest, "接收者名称过长")
		return nil
	}
	if in.ProfileID <= 0 {
		jsonError(w, http.StatusBadRequest, "请选择订阅组")
		return nil
	}
	if _, err := s.store.GetProfile(in.ProfileID); err != nil {
		jsonError(w, http.StatusBadRequest, "订阅组不存在")
		return nil
	}
	if in.QuotaBytes < 0 {
		jsonError(w, http.StatusBadRequest, "流量额度不能为负数")
		return nil
	}
	if in.ResetPeriod == "" {
		in.ResetPeriod = "none"
	}
	if !validResetPeriod(in.ResetPeriod) {
		jsonError(w, http.StatusBadRequest, "重置周期无效")
		return nil
	}
	expires, err := parseExpiry(in.ExpiresAt)
	if err != nil {
		jsonError(w, http.StatusBadRequest, "到期时间格式无效，应为 ISO 8601")
		return nil
	}
	rec := &store.Recipient{
		ProfileID:   in.ProfileID,
		Name:        in.Name,
		QuotaBytes:  in.QuotaBytes,
		ResetPeriod: in.ResetPeriod,
		ExpiresAt:   expires,
		Note:        in.Note,
		Enabled:     true,
	}
	if in.Enabled != nil {
		rec.Enabled = *in.Enabled
	}
	if existing != nil {
		rec.ID = existing.ID
		rec.Token = existing.Token
		rec.ReportKey = existing.ReportKey
		rec.UsedBytes = existing.UsedBytes
		rec.LastResetAt = existing.LastResetAt
		if in.Enabled == nil {
			rec.Enabled = existing.Enabled
		}
	}
	return rec
}

func (s *Server) handleCreateRecipient(w http.ResponseWriter, r *http.Request) {
	var in recipientInput
	if !readJSON(w, r, &in) {
		return
	}
	rec := s.validateRecipientInput(w, &in, nil)
	if rec == nil {
		return
	}
	if in.PlanID != nil {
		plan, err := s.store.GetPlan(*in.PlanID)
		if err != nil || !plan.Enabled {
			jsonError(w, http.StatusBadRequest, "套餐不存在或已停用")
			return
		}
		// Create with a clean slate, then ApplyPlan stamps quota/expiry and
		// records the first paid order atomically.
		rec.QuotaBytes = 0
		rec.ExpiresAt = nil
		rec.ResetPeriod = plan.ResetPeriod
		if rec.ResetPeriod == "" {
			rec.ResetPeriod = "none"
		}
	}
	id, err := s.store.CreateRecipient(rec)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			jsonError(w, http.StatusConflict, "密钥碰撞，请重试")
			return
		}
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var order *store.Order
	if in.PlanID != nil {
		plan, _ := s.store.GetPlan(*in.PlanID)
		order, err = s.store.ApplyPlan(id, plan, "创建时开通套餐")
		if err != nil {
			_ = s.store.DeleteRecipient(id)
			jsonError(w, http.StatusInternalServerError, "开通套餐失败: "+err.Error())
			return
		}
	}
	rec, _ = s.store.GetRecipient(id)
	rec = s.normalizeRecipient(rec)
	payload := map[string]any{"recipient": s.recipientView(r, rec)}
	if order != nil {
		payload["order"] = order
	}
	writeJSON(w, http.StatusCreated, payload)
}

func (s *Server) handleUpdateRecipient(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		jsonError(w, http.StatusBadRequest, "无效的 ID")
		return
	}
	existing, err := s.store.GetRecipient(id)
	if err != nil {
		jsonError(w, http.StatusNotFound, "接收者不存在")
		return
	}
	var in recipientInput
	if !readJSON(w, r, &in) {
		return
	}
	rec := s.validateRecipientInput(w, &in, existing)
	if rec == nil {
		return
	}
	if err := s.store.UpdateRecipient(rec); err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	updated, _ := s.store.GetRecipient(id)
	updated = s.normalizeRecipient(updated)
	writeJSON(w, http.StatusOK, s.recipientView(r, updated))
}

func (s *Server) handleDeleteRecipient(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		jsonError(w, http.StatusBadRequest, "无效的 ID")
		return
	}
	if err := s.store.DeleteRecipient(id); err != nil {
		jsonError(w, http.StatusNotFound, "接收者不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleResetRecipientTraffic(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		jsonError(w, http.StatusBadRequest, "无效的 ID")
		return
	}
	if _, err := s.store.GetRecipient(id); err != nil {
		jsonError(w, http.StatusNotFound, "接收者不存在")
		return
	}
	if err := s.store.ResetRecipientTraffic(id); err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	rec, _ := s.store.GetRecipient(id)
	writeJSON(w, http.StatusOK, s.recipientView(r, rec))
}

func (s *Server) handleRotateRecipientKeys(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		jsonError(w, http.StatusBadRequest, "无效的 ID")
		return
	}
	if _, err := s.store.GetRecipient(id); err != nil {
		jsonError(w, http.StatusNotFound, "接收者不存在")
		return
	}
	token, reportKey, err := s.store.RotateRecipientKeys(id)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token": token, "report_key": reportKey, "sub_url": s.subURL(r, token),
	})
}

func (s *Server) handleRecipientUsage(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		jsonError(w, http.StatusBadRequest, "无效的 ID")
		return
	}
	if _, err := s.store.GetRecipient(id); err != nil {
		jsonError(w, http.StatusNotFound, "接收者不存在")
		return
	}
	days := 30
	if v := r.URL.Query().Get("days"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 365 {
			days = n
		}
	}
	items, err := s.store.RecipientUsage(id, days)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	byDay := map[string]store.DailyUsage{}
	for _, item := range items {
		byDay[item.Day] = item
	}
	filled := make([]store.DailyUsage, 0, days)
	start := time.Now().UTC().AddDate(0, 0, -days+1)
	for i := 0; i < days; i++ {
		day := start.AddDate(0, 0, i).Format("2006-01-02")
		item, ok := byDay[day]
		if !ok {
			item = store.DailyUsage{Day: day}
		}
		filled = append(filled, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": filled, "days": days})
}

type applyPlanInput struct {
	PlanID int64  `json:"plan_id"`
	Note   string `json:"note"`
}

func (s *Server) handleApplyPlan(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		jsonError(w, http.StatusBadRequest, "无效的 ID")
		return
	}
	rec, err := s.store.GetRecipient(id)
	if err != nil {
		jsonError(w, http.StatusNotFound, "接收者不存在")
		return
	}
	var in applyPlanInput
	if !readJSON(w, r, &in) {
		return
	}
	plan, err := s.store.GetPlan(in.PlanID)
	if err != nil || !plan.Enabled {
		jsonError(w, http.StatusBadRequest, "套餐不存在或已停用")
		return
	}
	if in.Note == "" {
		in.Note = "手动开通/续费 " + plan.Name
	}
	order, err := s.store.ApplyPlan(rec.ID, plan, in.Note)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}
	rec, _ = s.store.GetRecipient(id)
	rec = s.normalizeRecipient(rec)
	writeJSON(w, http.StatusOK, map[string]any{
		"recipient": s.recipientView(r, rec),
		"order":     order,
	})
}
