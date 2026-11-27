package welcome

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"

	"tg-bot-replicator/internal/bot"
	"tg-bot-replicator/internal/miniapp"
)

func TestModuleEntryPoints(t *testing.T) {
	commands := bot.Commands{}
	api := http.NewServeMux()
	Register(commands, api, "https://example.com/app/")
	start, ok, err := commands.Dispatch(context.Background(), "ExampleBot", "/start", bot.Message{})
	if err != nil || !ok || start.Text == "" || start.MiniAppURL != "https://example.com/app/" {
		t.Fatal("incomplete start response")
	}

	const token = "offline-test-token"
	const user = `{"id":42,"first_name":"Анна"}`
	date := strconv.FormatInt(time.Now().Unix(), 10)
	key := hmac.New(sha256.New, []byte("WebAppData"))
	key.Write([]byte(token))
	mac := hmac.New(sha256.New, key.Sum(nil))
	mac.Write([]byte("auth_date=" + date + "\nuser=" + user))
	data := url.Values{"auth_date": {date}, "user": {user}, "hash": {hex.EncodeToString(mac.Sum(nil))}}.Encode()
	protected := miniapp.Protect(token, api)
	req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	w := httptest.NewRecorder()
	protected.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatal("missing header was accepted")
	}
	req.Header.Set("Authorization", "tma "+data)
	w = httptest.NewRecorder()
	protected.ServeHTTP(w, req)
	var got miniapp.User
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.ID != 42 || got.FirstName != "Анна" {
		t.Fatal("wrong authenticated profile")
	}
	req.Header.Add("Authorization", "tma "+data)
	w = httptest.NewRecorder()
	protected.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatal("duplicated headers were accepted")
	}
}
