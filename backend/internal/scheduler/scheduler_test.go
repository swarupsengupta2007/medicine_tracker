package scheduler

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/swarup/medicine_tracker/backend/internal/db"
	"github.com/swarup/medicine_tracker/backend/internal/notify"
)

type spySender struct {
	sent []notify.Message
}

func (s *spySender) Send(_ context.Context, _ string, _ string, msg notify.Message) error {
	s.sent = append(s.sent, msg)
	return nil
}

func TestSchedulerDigestAndDeduplication(t *testing.T) {
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer conn.Close()

	now := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC) // Thursday
	ts := now.Format(time.RFC3339)

	// Seed user + daily channel + group + product + expiring/distant batches + low stock threshold
	_, err = conn.Exec(`
		INSERT INTO users (id, username, display_name, password_hash, role, is_active, created_at, updated_at)
		VALUES (1, 'swarup', 'Swarup', 'hash', 'admin', 1, ?, ?);

		INSERT INTO user_notification_channels (user_id, channel_type, label, target_url, digest_frequency, lead_days_csv, notify_low_stock, is_enabled, created_at, updated_at)
		VALUES (1, 'ntfy', 'Phone', 'https://ntfy.sh/test', 'daily', '90,30,0', 1, 1, ?, ?);

		INSERT INTO composition_groups (id, category_id, canonical_key, display_name, low_stock_threshold, low_stock_unit, created_at, updated_at)
		VALUES (1, 1, 'paracetamol:650mg', 'Paracetamol 650mg', 10, 'tablets', ?, ?);

		INSERT INTO products (id, composition_group_id, brand_name, brand_norm, default_unit, created_at, updated_at)
		VALUES (1, 1, 'Dolo 650', 'dolo 650', 'tablets', ?, ?);

		INSERT INTO batches (product_id, location_id, expiry_ym, quantity, initial_quantity, unit, status, created_at, updated_at) VALUES
			(1, 1, '2026-11', 2, 10, 'tablets', 'active', ?, ?),
			(1, 2, '2027-01', 3, 10, 'tablets', 'active', ?, ?),
			(1, 1, '2028-12', 4, 10, 'tablets', 'active', ?, ?);
	`, ts, ts, ts, ts, ts, ts, ts, ts, ts, ts, ts, ts, ts, ts)
	if err != nil {
		t.Fatalf("seed data: %v", err)
	}

	spy := &spySender{}
	svc := NewService(conn, spy, time.Hour)

	if err := svc.RunOnce(context.Background(), now); err != nil {
		t.Fatalf("RunOnce error: %v", err)
	}
	if len(spy.sent) != 1 {
		t.Fatalf("expected 1 digest sent, got %d", len(spy.sent))
	}

	body := spy.sent[0].Body
	if !strings.Contains(body, "[EXPIRED] Dolo 650") {
		t.Fatalf("expected EXPIRED line in digest, got:\n%s", body)
	}
	if !strings.Contains(body, "[90d] Dolo 650") {
		t.Fatalf("expected 90d expiring line for 2027-01, got:\n%s", body)
	}
	if strings.Contains(body, "12/2028") {
		t.Fatalf("did not expect distant 2028-12 batch in digest, got:\n%s", body)
	}
	if !strings.Contains(body, "[LOW STOCK] Paracetamol 650mg") {
		t.Fatalf("expected LOW STOCK line (9 <= 10), got:\n%s", body)
	}

	// Second run on the same day must deduplicate everything.
	if err := svc.RunOnce(context.Background(), now); err != nil {
		t.Fatalf("second RunOnce error: %v", err)
	}
	if len(spy.sent) != 1 {
		t.Fatalf("expected deduplication to keep sent count at 1, got %d", len(spy.sent))
	}
}

func TestSchedulerWeeklyCadence(t *testing.T) {
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer conn.Close()

	thursday := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	monday := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	ts := thursday.Format(time.RFC3339)

	_, err = conn.Exec(`
		INSERT INTO users (id, username, display_name, password_hash, role, is_active, created_at, updated_at)
		VALUES (1, 'swarup', 'Swarup', 'hash', 'admin', 1, ?, ?);
		INSERT INTO user_notification_channels (user_id, channel_type, label, target_url, digest_frequency, lead_days_csv, notify_low_stock, is_enabled, created_at, updated_at)
		VALUES (1, 'ntfy', 'Weekly', 'https://ntfy.sh/test', 'weekly', '30', 0, 1, ?, ?);
		INSERT INTO composition_groups (id, category_id, canonical_key, display_name, created_at, updated_at)
		VALUES (1, 1, 'cetirizine:10mg', 'Cetirizine 10mg', ?, ?);
		INSERT INTO products (id, composition_group_id, brand_name, brand_norm, default_unit, created_at, updated_at)
		VALUES (1, 1, 'Cetzine', 'cetzine', 'tablets', ?, ?);
		INSERT INTO batches (product_id, location_id, expiry_ym, quantity, initial_quantity, unit, status, created_at, updated_at)
		VALUES (1, 1, '2026-12', 5, 10, 'tablets', 'active', ?, ?);
	`, ts, ts, ts, ts, ts, ts, ts, ts, ts, ts)
	if err != nil {
		t.Fatalf("seed weekly: %v", err)
	}

	spy := &spySender{}
	svc := NewService(conn, spy, time.Hour)

	if err := svc.RunOnce(context.Background(), thursday); err != nil {
		t.Fatalf("thursday RunOnce: %v", err)
	}
	if len(spy.sent) != 0 {
		t.Fatalf("expected 0 sends on Thursday for weekly digest, got %d", len(spy.sent))
	}

	if err := svc.RunOnce(context.Background(), monday); err != nil {
		t.Fatalf("monday RunOnce: %v", err)
	}
	if len(spy.sent) != 1 {
		t.Fatalf("expected 1 send on Monday for weekly digest, got %d", len(spy.sent))
	}
}
