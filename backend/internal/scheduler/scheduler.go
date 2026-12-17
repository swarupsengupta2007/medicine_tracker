package scheduler

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/swarup/medicine_tracker/backend/internal/model"
	"github.com/swarup/medicine_tracker/backend/internal/notify"
)

// Service periodically evaluates expiring batches and low-stock composition groups.
type Service struct {
	db       *sql.DB
	sender   notify.Sender
	interval time.Duration
}

// NewService constructs a scheduler Service.
func NewService(db *sql.DB, sender notify.Sender, interval time.Duration) *Service {
	if interval <= 0 {
		interval = time.Hour
	}
	return &Service{
		db:       db,
		sender:   sender,
		interval: interval,
	}
}

// Start runs the periodic evaluation loop until ctx is canceled.
func (s *Service) Start(ctx context.Context) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.RunOnce(ctx, time.Now().UTC()); err != nil {
				log.Printf("scheduler digest error: %v", err)
			}
		}
	}
}

// RunOnce evaluates pending alerts across active users and logs deduplicated dispatches.
func (s *Service) RunOnce(ctx context.Context, now time.Time) error {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, user_id, channel_type, target_url, digest_frequency, lead_days_csv, notify_low_stock
		FROM user_notification_channels
		WHERE is_enabled = 1 AND digest_frequency <> 'disabled'
	`)
	if err != nil {
		return err
	}

	type channelCfg struct {
		id        int64
		userID    int64
		chType    string
		target    string
		freq      string
		leadCSV   string
		notifyLow bool
	}

	var channels []channelCfg
	for rows.Next() {
		var c channelCfg
		var lowInt int
		if err := rows.Scan(&c.id, &c.userID, &c.chType, &c.target, &c.freq, &c.leadCSV, &lowInt); err != nil {
			rows.Close()
			return err
		}
		c.notifyLow = lowInt == 1
		channels = append(channels, c)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	for _, ch := range channels {
		if ch.freq == "weekly" && now.Weekday() != time.Monday {
			continue
		}
		lines, alertKeys, err := s.collectAlertsForChannel(ctx, ch.userID, ch.leadCSV, ch.notifyLow, now)
		if err != nil {
			return err
		}
		if len(lines) == 0 {
			continue
		}

		msg := notify.Message{
			Title: "Medicine Tracker Digest",
			Body:  strings.Join(lines, "\n"),
		}
		sendErr := s.sender.Send(ctx, ch.chType, ch.target, msg)
		status := "sent"
		errText := ""
		if sendErr != nil {
			status = "failed"
			errText = sendErr.Error()
		}

		ts := now.Format(time.RFC3339)
		for _, key := range alertKeys {
			_, _ = s.db.ExecContext(ctx, `
				INSERT OR IGNORE INTO notification_log (user_id, channel_id, alert_key, sent_at, status, error_message)
				VALUES (?, ?, ?, ?, ?, ?)
			`, ch.userID, ch.id, key, ts, status, errText)
		}
	}

	return nil
}

func (s *Service) collectAlertsForChannel(
	ctx context.Context,
	userID int64,
	leadCSV string,
	notifyLow bool,
	now time.Time,
) ([]string, []string, error) {
	sentKeys, err := s.loadSentKeys(ctx, userID)
	if err != nil {
		return nil, nil, err
	}

	leadDays := parseLeadDays(leadCSV)
	rows, err := s.db.QueryContext(ctx, `
		SELECT b.id, p.brand_name, cg.display_name, l.name, b.expiry_ym, b.quantity, b.unit
		FROM batches b
		JOIN products p ON p.id = b.product_id
		JOIN composition_groups cg ON cg.id = p.composition_group_id
		JOIN locations l ON l.id = b.location_id
		WHERE b.status = 'active'
		ORDER BY b.expiry_ym ASC
	`)
	if err != nil {
		return nil, nil, err
	}

	var lines []string
	var keys []string

	for rows.Next() {
		var batchID int64
		var brand, comp, loc, ym, unit string
		var qty float64
		if err := rows.Scan(&batchID, &brand, &comp, &loc, &ym, &qty, &unit); err != nil {
			rows.Close()
			return nil, nil, err
		}

		end, err := model.ExpiryMonthEnd(ym)
		if err != nil {
			continue
		}
		daysLeft := int(end.Sub(now).Hours() / 24)
		tier := matchExpiryTier(daysLeft, leadDays)
		if tier == "" {
			continue
		}

		alertKey := fmt.Sprintf("batch:%d:%s:%s", batchID, tier, ym)
		if sentKeys[alertKey] {
			continue
		}

		lines = append(lines, fmt.Sprintf("- [%s] %s (%s) — %.4g %s in %s (EXP %s)",
			tier, brand, comp, qty, unit, loc, model.FormatExpiryMMYYYY(ym)))
		keys = append(keys, alertKey)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, nil, err
	}
	rows.Close()

	if notifyLow {
		lowRows, err := s.db.QueryContext(ctx, `
			SELECT cg.id, cg.display_name, cg.low_stock_threshold, cg.low_stock_unit,
			       COALESCE(SUM(b.quantity), 0) AS total_qty
			FROM composition_groups cg
			LEFT JOIN products p ON p.composition_group_id = cg.id
			LEFT JOIN batches b ON b.product_id = p.id AND b.status = 'active'
			WHERE cg.low_stock_threshold IS NOT NULL
			GROUP BY cg.id
			HAVING total_qty <= cg.low_stock_threshold
		`)
		if err != nil {
			return nil, nil, err
		}

		dayStamp := now.Format("2006-01-02")
		for lowRows.Next() {
			var groupID int64
			var disp, unit string
			var thresh, total float64
			if err := lowRows.Scan(&groupID, &disp, &thresh, &unit, &total); err != nil {
				lowRows.Close()
				return nil, nil, err
			}
			alertKey := fmt.Sprintf("group:%d:low:%s", groupID, dayStamp)
			if sentKeys[alertKey] {
				continue
			}
			lines = append(lines, fmt.Sprintf("- [LOW STOCK] %s — %.4g %s remaining (threshold %.4g)",
				disp, total, unit, thresh))
			keys = append(keys, alertKey)
		}
		if err := lowRows.Err(); err != nil {
			lowRows.Close()
			return nil, nil, err
		}
		lowRows.Close()
	}

	return lines, keys, nil
}

func (s *Service) loadSentKeys(ctx context.Context, userID int64) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT alert_key FROM notification_log
		WHERE user_id = ? AND status = 'sent'
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	keys := make(map[string]bool)
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		keys[k] = true
	}
	return keys, rows.Err()
}

func parseLeadDays(csv string) []int {
	parts := strings.Split(csv, ",")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		if n, err := strconv.Atoi(strings.TrimSpace(p)); err == nil && n >= 0 {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		return []int{90, 30, 0}
	}
	return out
}

func matchExpiryTier(daysLeft int, leadDays []int) string {
	if daysLeft < 0 {
		return "EXPIRED"
	}
	best := -1
	for _, d := range leadDays {
		if daysLeft <= d && (best == -1 || d < best) {
			best = d
		}
	}
	if best == -1 {
		return ""
	}
	return fmt.Sprintf("%dd", best)
}
