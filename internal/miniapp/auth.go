// Package miniapp authenticates Telegram Mini App requests at the HTTP boundary.
package miniapp

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

type User struct {
	ID        int64  `json:"id"`
	FirstName string `json:"first_name"`
}

type userKey struct{}

func CurrentUser(ctx context.Context) (User, bool) {
	user, ok := ctx.Value(userKey{}).(User)
	return user, ok
}

const maxAge = 5 * time.Minute

func authenticate(token, raw string, now time.Time) (User, bool) {
	if token == "" || raw == "" || len(raw) > 16384 {
		return User{}, false
	}
	fields, err := url.ParseQuery(raw)
	if err != nil {
		return User{}, false
	}
	keys := make([]string, 0, len(fields))
	for k, values := range fields {
		// Keep the canonical key=value lines unambiguous.
		if len(values) != 1 || k == "" || strings.ContainsAny(k, "=\r\n") || strings.ContainsAny(values[0], "\r\n") {
			return User{}, false
		}
		if k != "hash" {
			keys = append(keys, k)
		}
	}
	hash, err := hex.DecodeString(fields.Get("hash"))
	if err != nil || len(hash) != sha256.Size {
		return User{}, false
	}
	sort.Strings(keys)
	lines := make([]string, 0, len(keys))
	for _, k := range keys {
		lines = append(lines, k+"="+fields.Get(k))
	}
	secret := hmac.New(sha256.New, []byte("WebAppData"))
	secret.Write([]byte(token))
	signature := hmac.New(sha256.New, secret.Sum(nil))
	signature.Write([]byte(strings.Join(lines, "\n")))
	if !hmac.Equal(hash, signature.Sum(nil)) {
		return User{}, false
	}
	issued, err := strconv.ParseInt(fields.Get("auth_date"), 10, 64)
	if err != nil || issued < now.Add(-maxAge).Unix() || issued > now.Unix() {
		return User{}, false
	}
	var user User
	if err := json.Unmarshal([]byte(fields.Get("user")), &user); err != nil || user.ID <= 0 || user.ID > 1<<52-1 || user.FirstName == "" {
		return User{}, false
	}
	return user, true
}

func Protect(token string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if token == "" {
			http.Error(w, "Mini App authentication is not configured", http.StatusServiceUnavailable)
			return
		}
		headers := r.Header.Values("Authorization")
		if len(headers) == 1 {
			scheme, raw, ok := strings.Cut(headers[0], " ")
			if ok && strings.EqualFold(scheme, "tma") {
				if user, valid := authenticate(token, raw, time.Now()); valid {
					next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey{}, user)))
					return
				}
			}
		}
		http.Error(w, "invalid Telegram initData", http.StatusUnauthorized)
	})
}
