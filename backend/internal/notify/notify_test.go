package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMultiSenderNtfyAndWebhook(t *testing.T) {
	var gotTitle, gotTags, gotBody, gotContentType string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotTitle = r.Header.Get("Title")
		gotTags = r.Header.Get("Tags")
		gotContentType = r.Header.Get("Content-Type")
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	sender := NewMultiSender()
	msg := Message{Title: "Med Alert", Body: "Dolo 650 expires soon"}

	if err := sender.Send(context.Background(), "ntfy", srv.URL+"/meds", msg); err != nil {
		t.Fatalf("ntfy Send error: %v", err)
	}
	if gotTitle != "Med Alert" || gotTags != "pill,bell" || gotBody != "Dolo 650 expires soon" {
		t.Fatalf("unexpected ntfy headers/body: title=%q tags=%q body=%q", gotTitle, gotTags, gotBody)
	}

	if err := sender.Send(context.Background(), "webhook", srv.URL+"/hook", msg); err != nil {
		t.Fatalf("webhook Send error: %v", err)
	}
	if gotContentType != "application/json" {
		t.Fatalf("expected application/json, got %q", gotContentType)
	}
	var decoded Message
	if err := json.Unmarshal([]byte(gotBody), &decoded); err != nil {
		t.Fatalf("unmarshal webhook JSON: %v", err)
	}
	if decoded != msg {
		t.Fatalf("unexpected webhook payload: %+v", decoded)
	}
}

func TestMultiSenderErrors(t *testing.T) {
	sender := NewMultiSender()
	if err := sender.Send(context.Background(), "ntfy", "", Message{Title: "x"}); err == nil {
		t.Fatal("expected error for empty target URL")
	}

	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusBadGateway)
	}))
	defer errSrv.Close()

	if err := sender.Send(context.Background(), "webhook", errSrv.URL, Message{Body: "x"}); err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatalf("expected HTTP 502 error, got %v", err)
	}

	if err := sender.Send(context.Background(), "telegram", "not-a-valid-shoutrrr-url", Message{Body: "x"}); err == nil {
		t.Fatal("expected error for invalid shoutrrr URL")
	}
}
