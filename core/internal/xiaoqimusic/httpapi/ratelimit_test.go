package httpapi

import (
	"testing"
	"time"
)

func TestIPRateLimiterEnforcesScopeAndWindow(t *testing.T) {
	lim := newIPRateLimiter()
	for i := 0; i < 3; i++ {
		if !lim.Allow("qr_start_qs", "1.2.3.4", 3, 40*time.Millisecond) {
			t.Fatalf("expected request %d to be allowed", i+1)
		}
	}
	if lim.Allow("qr_start_qs", "1.2.3.4", 3, 40*time.Millisecond) {
		t.Fatal("expected 4th request from same IP in window to be rejected")
	}
	if !lim.Allow("qr_start_qs", "5.6.7.8", 3, 40*time.Millisecond) {
		t.Fatal("expected request from different IP to be allowed")
	}
	if !lim.Allow("other_scope", "1.2.3.4", 3, 40*time.Millisecond) {
		t.Fatal("expected request in different scope to be allowed")
	}
	time.Sleep(55 * time.Millisecond)
	if !lim.Allow("qr_start_qs", "1.2.3.4", 3, 40*time.Millisecond) {
		t.Fatal("expected request to be allowed after window reset")
	}
}
