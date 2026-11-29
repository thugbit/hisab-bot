package telegram

import (
	"context"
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
