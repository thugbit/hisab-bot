package telegram

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestErrorsNeverCarryTheToken is the §11 logging guard at its source: a
// transport failure normally reports the full request URL, which begins with
// .../bot<TOKEN>/. If that ever reaches a log, the token is gone.
func TestErrorsNeverCarryTheToken(t *testing.T) {
	const token = "1234567890:SECRET-FOR-TEST-ONLY"
	c := NewClient(token)
	// Nothing listens here, so http.Do fails with a *url.Error that embeds
	// the whole URL — including the token.
	c.SetBaseURL("http://127.0.0.1:1/bot" + token)

	_, err := c.GetMe(context.Background())
	if err == nil {
		t.Fatal("expected a connection error")
	}
	if strings.Contains(err.Error(), token) {
		t.Fatalf("token leaked into the error: %v", err)
	}
	if !strings.Contains(err.Error(), "***") {
		t.Fatalf("token was not redacted away: %v", err)
	}

	// The same must hold for every method that can hit the network.
	errs := []error{}
	if _, e := c.GetUpdates(context.Background(), 0, 1); e != nil {
		errs = append(errs, e)
	}
	if e := c.DeleteMessage(context.Background(), 1, 1); e != nil {
		errs = append(errs, e)
	}
	if len(errs) == 0 {
		t.Fatal("expected transport errors")
	}
	for _, e := range errs {
		if strings.Contains(e.Error(), token) {
			t.Fatalf("token leaked: %v", e)
		}
	}
}

func fakeServer(t *testing.T, handler func(method string, req map[string]any) (any, int)) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		result, code := handler(method, req)
		w.Header().Set("Content-Type", "application/json")
		if code != 0 {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": false, "error_code": code, "description": "Too Many Requests: retry after 3",
				"parameters": map[string]any{"retry_after": 3},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": result})
	}))
	t.Cleanup(srv.Close)
	c := NewClient("tok")
	c.SetBaseURL(srv.URL + "/bottok")
	return c
}

// TestTextIsSentAsHTML: every screen is HTML, so both send and edit must say so.
func TestTextIsSentAsHTML(t *testing.T) {
	got := map[string]string{}
	c := fakeServer(t, func(method string, req map[string]any) (any, int) {
		got[method], _ = req["parse_mode"].(string)
		return map[string]any{"message_id": 5}, 0
	})
	if _, err := c.SendMessage(context.Background(), 1, "<b>x</b>", nil); err != nil {
		t.Fatal(err)
	}
	if err := c.EditMessageText(context.Background(), 1, 5, "<b>y</b>", nil); err != nil {
		t.Fatal(err)
	}
	if got["sendMessage"] != "HTML" || got["editMessageText"] != "HTML" {
		t.Fatalf("parse modes = %v, want HTML for both", got)
	}
}

// TestSilentSend: only SendMessageSilent asks Telegram not to notify.
func TestSilentSend(t *testing.T) {
	var got []any
	c := fakeServer(t, func(method string, req map[string]any) (any, int) {
		if method == "sendMessage" {
			got = append(got, req["disable_notification"])
		}
		return map[string]any{"message_id": 5}, 0
	})
	if _, err := c.SendMessage(context.Background(), 1, "loud", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SendMessageSilent(context.Background(), 1, "quiet", nil); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != nil || got[1] != true {
		t.Fatalf("disable_notification per send = %v, want [<absent> true]", got)
	}
}

func TestDeleteMessagesBatchLimit(t *testing.T) {
	var ids []any
	c := fakeServer(t, func(method string, req map[string]any) (any, int) {
		if method == "deleteMessages" {
			ids, _ = req["message_ids"].([]any)
		}
		return true, 0
	})
	if err := c.DeleteMessages(context.Background(), 1, []int64{3, 2, 1}); err != nil {
		t.Fatal(err)
	}
	if len(ids) != 3 {
		t.Fatalf("sent ids = %v", ids)
	}
	if err := c.DeleteMessages(context.Background(), 1, nil); err != nil {
		t.Fatalf("empty batch should be a no-op: %v", err)
	}
	if err := c.DeleteMessages(context.Background(), 1, make([]int64, MaxDeleteBatch+1)); err == nil {
		t.Fatal("more than 100 ids must be rejected before the network")
	}
}

func TestRetryAfterIsSurfaced(t *testing.T) {
	c := fakeServer(t, func(string, map[string]any) (any, int) { return nil, 429 })
	err := c.DeleteMessages(context.Background(), 1, []int64{1})
	wait, ok := RetryAfter(err)
	if !ok || wait != 3 {
		t.Fatalf("RetryAfter(%v) = %d, %v; want 3, true", err, wait, ok)
	}
	if _, ok := RetryAfter(nil); ok {
		t.Fatal("nil error is not a rate limit")
	}
}
