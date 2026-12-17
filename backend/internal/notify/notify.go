package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/nicholas-fedor/shoutrrr"
)

// Message represents an outbound alert digest sent to a user's configured channel.
type Message struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// Sender dispatches a message to a configured user notification channel.
type Sender interface {
	Send(ctx context.Context, channelType, targetURL string, msg Message) error
}

// MultiSender dispatches native ntfy/webhook HTTP alerts and delegates Shoutrrr URLs
// (ntfy://, gotify://, telegram://, discord://, smtp://, generic://, etc.).
type MultiSender struct {
	httpClient *http.Client
}

// NewMultiSender constructs a MultiSender with reasonable outbound timeouts.
func NewMultiSender() *MultiSender {
	return &MultiSender{
		httpClient: &http.Client{Timeout: 15 * time.Second},
	}
}

// Send delivers msg via HTTP ntfy/webhook or Shoutrrr URL.
func (s *MultiSender) Send(ctx context.Context, channelType, targetURL string, msg Message) error {
	target := strings.TrimSpace(targetURL)
	if target == "" {
		return errors.New("notification target URL is empty")
	}

	chType := strings.ToLower(strings.TrimSpace(channelType))
	isHTTP := strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://")

	if isHTTP && chType == "ntfy" {
		return s.sendNtfy(ctx, target, msg)
	}
	if isHTTP && (chType == "webhook" || chType == "") {
		return s.sendWebhook(ctx, target, msg)
	}

	// Delegate Shoutrrr URLs (gotify://, telegram://, discord://, smtp://, ntfy://, etc.).
	formatted := msg.Body
	if msg.Title != "" {
		formatted = msg.Title + "\n\n" + msg.Body
	}
	return shoutrrr.SendContext(ctx, target, formatted, nil)
}

func (s *MultiSender) sendNtfy(ctx context.Context, endpoint string, msg Message) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(msg.Body))
	if err != nil {
		return err
	}
	if msg.Title != "" {
		req.Header.Set("Title", msg.Title)
	}
	req.Header.Set("Tags", "pill,bell")

	res, err := s.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return fmt.Errorf("ntfy HTTP %d: %s", res.StatusCode, strings.TrimSpace(string(raw)))
	}
	return nil
}

func (s *MultiSender) sendWebhook(ctx context.Context, target string, msg Message) error {
	payload, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	res, err := s.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return fmt.Errorf("webhook HTTP %d: %s", res.StatusCode, strings.TrimSpace(string(raw)))
	}
	return nil
}
