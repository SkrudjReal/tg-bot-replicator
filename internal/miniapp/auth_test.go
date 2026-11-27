package miniapp

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestAuthenticate(t *testing.T) {
	// Generated independently with Python's hmac.digest using a synthetic key.
	const token = "offline-test-token"
	const hash = "adf1d2c7fe83da5d73a473ac4de65520b81d72b558d256799d4000252dc1b263"
	const epoch = 1700000000
	base := "signature=signature-1&user=" + url.QueryEscape(`{"id":4503599627370495,"first_name":"Анна +"}`) + "&hash=" + hash + "&auth_date=1700000000"
	for _, age := range []int64{0, 300} {
		user, ok := authenticate(token, base, time.Unix(epoch+age, 0))
		if !ok || user.ID != 4503599627370495 || user.FirstName != "Анна +" {
			t.Fatalf("invalid vector result: %#v", user)
		}
	}
	tests := []struct {
		name, key, data string
		offset          int64
	}{
		{"wrong key", "another-token", base, 0},
		{"unconfigured", "", base, 0},
		{"expired", token, base, 301},
		{"future", token, base, -1},
		{"duplicate hash", token, base + "&hash=" + hash, 0},
		{"duplicate user", token, base + "&%75ser=1", 0},
		{"invalid escaping", token, base + "&extra=%XY", 0},
		{"altered signature", token, strings.Replace(base, "signature-1", "signature-2", 1), 0},
		{"malformed hash", token, strings.Replace(base, hash, "AB", 1), 0},
		{"unsigned field", token, base + "&extra=1", 0},
		{"oversized", token, base + strings.Repeat("a", 16384), 0},
		{"missing user fields", token, "auth_date=1700000000&signature=signature-1&user=%7B%7D&hash=4ef063c526e5c2322561596b4fba8abb22adc200a4432774ff297c6b5ae39630", 0},
		{"zero user ID", token, strings.NewReplacer("4503599627370495", "0", hash, "fc6f05fd114dc6e599ff33b72abd0938edb7f3453c73a4960499d2ddc9338631").Replace(base), 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, ok := authenticate(tc.key, tc.data, time.Unix(epoch+tc.offset, 0)); ok {
				t.Fatal("accepted invalid initData")
			}
		})
	}
}
