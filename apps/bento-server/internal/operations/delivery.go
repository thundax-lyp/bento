package operations

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"
)

// RunDelivery retries the oldest committed event. A 2xx acknowledges the
// event. Delivery is at least once if the receiver accepts it before a
// database or process failure.
func (m Monitor) RunDelivery(ctx context.Context) {
	if m.Webhook == "" {
		return
	}
	client := &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		attempt, cancel := context.WithTimeout(ctx, 7*time.Second)
		delivered, err := m.deliver(attempt, client)
		cancel()
		if err != nil && ctx.Err() == nil {
			log.Print("Bento alert delivery failed, retrying")
		}
		if delivered {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (m Monitor) deliver(ctx context.Context, client *http.Client) (bool, error) {
	tx, err := m.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var acquired bool
	if err := tx.QueryRowContext(ctx, "SELECT pg_try_advisory_xact_lock(967876412)").Scan(&acquired); err != nil || !acquired {
		return false, err
	}
	var id int64
	var payload []byte
	err = tx.QueryRowContext(ctx, "SELECT event_id, payload FROM bento_operations_delivery ORDER BY event_id LIMIT 1").Scan(&id, &payload)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.Webhook, bytes.NewReader(payload))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", strconv.FormatInt(id, 10))
	response, err := client.Do(req)
	if err != nil {
		return false, err
	}
	response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return false, errors.New("alert receiver rejected event")
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM bento_operations_delivery WHERE event_id = $1", id); err != nil {
		return false, err
	}
	return true, tx.Commit()
}
