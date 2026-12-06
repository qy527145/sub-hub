package store

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestResetDue(t *testing.T) {
	base := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	rec := Recipient{QuotaBytes: 100, ResetPeriod: "daily", LastResetAt: base}
	if rec.ResetDue(base.Add(10 * time.Hour)) {
		t.Fatal("same UTC day should not reset")
	}
	if !rec.ResetDue(base.Add(13 * time.Hour)) {
		t.Fatal("next UTC day should reset")
	}

	weekly := Recipient{QuotaBytes: 100, ResetPeriod: "weekly", LastResetAt: base}
	if !weekly.ResetDue(base.AddDate(0, 0, 8)) {
		t.Fatal("next ISO week should reset")
	}

	monthly := Recipient{QuotaBytes: 100, ResetPeriod: "monthly", LastResetAt: base}
	if monthly.ResetDue(base.AddDate(0, 0, 10)) {
		t.Fatal("same month should not reset")
	}
	if !monthly.ResetDue(base.AddDate(0, 1, 0)) {
		t.Fatal("next month should reset")
	}

	unlimited := Recipient{QuotaBytes: 0, ResetPeriod: "daily", LastResetAt: base}
	if unlimited.ResetDue(base.AddDate(0, 0, 5)) {
		t.Fatal("unlimited quota should not reset")
	}
}

func TestApplyPlanAndUsage(t *testing.T) {
	st := openTestStore(t)
	profileID, err := st.CreateProfile(&Profile{Name: "test", Slug: "test", Enabled: true, Dedupe: true, Target: "auto"})
	if err != nil {
		t.Fatal(err)
	}
	planID, err := st.CreatePlan(&Plan{
		Name: "Monthly", PriceCents: 2900, Currency: "CNY", QuotaBytes: 1000,
		DurationDays: 30, ResetPeriod: "monthly", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	plan, _ := st.GetPlan(planID)
	recID, err := st.CreateRecipient(&Recipient{ProfileID: profileID, Name: "u1", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	rec, _ := st.GetRecipient(recID)
	if _, err := st.ApplyPlan(recID, plan, "first"); err != nil {
		t.Fatal(err)
	}
	rec, _ = st.GetRecipient(recID)
	if rec.QuotaBytes != 1000 || rec.UsedBytes != 0 || rec.ResetPeriod != "monthly" {
		t.Fatalf("plan not applied: %+v", rec)
	}
	if rec.ExpiresAt == nil || time.Until(*rec.ExpiresAt) < 29*24*time.Hour {
		t.Fatalf("expiry not set: %v", rec.ExpiresAt)
	}
	firstExpiry := *rec.ExpiresAt

	if err := st.AddTraffic(rec, 100, 400, "test"); err != nil {
		t.Fatal(err)
	}
	rec, _ = st.GetRecipient(recID)
	if rec.UsedBytes != 500 {
		t.Fatalf("usage not accumulated: %d", rec.UsedBytes)
	}
	if _, err := st.ApplyPlan(recID, plan, "renew"); err != nil {
		t.Fatal(err)
	}
	rec, _ = st.GetRecipient(recID)
	if rec.UsedBytes != 0 || rec.QuotaBytes != 1000 {
		t.Fatalf("renewal should reset usage: %+v", rec)
	}
	if rec.ExpiresAt == nil || !rec.ExpiresAt.After(firstExpiry.Add(29*24*time.Hour)) {
		t.Fatalf("renewal should extend expiry: first=%v next=%v", firstExpiry, rec.ExpiresAt)
	}

	orders, err := st.ListOrders(10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if orders.Total != 2 || len(orders.Items) != 2 {
		t.Fatalf("expected two orders, got %+v", orders)
	}
	if orders.Items[0].Status != "paid" || orders.Items[0].AmountCents != 2900 {
		t.Fatalf("unexpected order: %+v", orders.Items[0])
	}
}

func TestRecipientResetAndCounts(t *testing.T) {
	st := openTestStore(t)
	profileID, _ := st.CreateProfile(&Profile{Name: "p", Slug: "p", Enabled: true, Dedupe: true, Target: "auto"})
	recID, _ := st.CreateRecipient(&Recipient{ProfileID: profileID, Name: "r", Enabled: true, QuotaBytes: 100})
	rec, _ := st.GetRecipient(recID)
	if err := st.AddTraffic(rec, 10, 20, "test"); err != nil {
		t.Fatal(err)
	}
	if err := st.RecordAccess(recID, "127.0.0.1", 50); err != nil {
		t.Fatal(err)
	}
	rec, _ = st.GetRecipient(recID)
	if rec.UsedBytes != 30 || rec.AccessCount != 1 || rec.DeliveredBytes != 50 {
		t.Fatalf("unexpected counters: %+v", rec)
	}
	if err := st.ResetRecipientTraffic(recID); err != nil {
		t.Fatal(err)
	}
	rec, _ = st.GetRecipient(recID)
	if rec.UsedBytes != 0 {
		t.Fatalf("usage not reset: %d", rec.UsedBytes)
	}
	counts, err := st.RecipientCountsByProfile()
	if err != nil {
		t.Fatal(err)
	}
	if counts[profileID] != 1 {
		t.Fatalf("unexpected counts: %+v", counts)
	}
}

func TestEnsureAdmin(t *testing.T) {
	st := openTestStore(t)
	created, err := st.EnsureAdmin("admin", "testpass123")
	if err != nil || !created {
		t.Fatalf("ensure admin: %v %v", created, err)
	}
	again, err := st.EnsureAdmin("admin", "other")
	if err != nil || again {
		t.Fatalf("second ensure should be a no-op: %v %v", again, err)
	}
	user, err := st.GetAdminByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	if !st.CheckPassword(user.ID, "testpass123") || st.CheckPassword(user.ID, "other") {
		t.Fatal("password check failed")
	}
}

func TestUpgradeFromSchemaV1(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(schemaV1); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("PRAGMA user_version = 1"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO upstreams(name, source, format, refresh_interval, created_at, updated_at)
		VALUES('old', 'url', 'auto', 3600, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ups, err := st.ListUpstreams()
	if err != nil {
		t.Fatal(err)
	}
	if len(ups) != 1 || ups[0].Name != "old" {
		t.Fatalf("unexpected upstreams: %+v", ups)
	}
	if ups[0].APIConfig.Preset != "" || ups[0].APIStatus.EmailMasked != "" {
		t.Fatalf("unexpected api defaults: %+v", ups[0])
	}
}
