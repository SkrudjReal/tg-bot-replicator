//go:build integration

package gtgproto

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	gotdsession "github.com/gotd/td/session"
	"github.com/i-execute/GTG/api"
	"github.com/i-execute/GTG/client"
	"tg-bot-replicator/internal/gotdstate"
	"tg-bot-replicator/internal/privatestate"
)

// TestLiveGTGUserSessionReadOnly borrows a stopped client's existing private
// session. It neither creates/imports a new account authorization nor saves,
// logs out or deletes the existing key. The same directory lock as MCP prevents
// concurrent use. All Telegram methods in this probe are reads or ping.
func TestLiveGTGUserSessionReadOnly(t *testing.T) {
	if os.Getenv("GTG_LIVE_USER") != "1" {
		t.Skip("explicit private live-user environment required")
	}
	dir := os.Getenv("MCP_STATE_DIR")
	expected, err := strconv.ParseInt(os.Getenv("GTG_LIVE_USER_EXPECTED_ID"), 10, 64)
	apiID, parseErr := strconv.Atoi(os.Getenv("TG_API_ID"))
	if dir == "" || err != nil || expected <= 0 || parseErr != nil || apiID <= 0 || os.Getenv("TG_API_HASH") == "" {
		t.Fatal("explicit private session directory, expected user and API credentials required")
	}
	lock, err := privatestate.Lock(dir)
	if err != nil {
		t.Fatal("user session still owned by another process or directory is not private")
	}
	defer lock.Close()
	path := filepath.Join(dir, "session.json")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 1<<20 {
		t.Fatal("expected an existing private session file within size limit")
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal("could not read private session for integrity check")
	}
	beforeHash := sha256.Sum256(original)
	clear(original)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	loader := gotdsession.Loader{Storage: gotdstate.SessionFile(path)}
	data, err := loader.Load(ctx)
	if err != nil {
		t.Fatal("could not read private session")
	}
	defer clear(data.AuthKey)
	defer func() {
		for dc, key := range data.DCs {
			clear(key.AuthKey)
			delete(data.DCs, dc)
		}
	}()
	if len(data.AuthKey) != 256 || data.Bot || (data.UserID != 0 && data.UserID != expected) || data.DC < 1 || data.DC > 5 || data.Addr == "" {
		t.Fatal("private session identity or DC does not match the selected test user")
	}
	cfg := client.Config{Endpoint: data.Addr, DC: data.DC, Transport: client.Intermediate, AuthKey: append([]byte(nil), data.AuthKey...), APIID: apiID, APIHash: []byte(os.Getenv("TG_API_HASH")), TimeOffset: int64(data.ServerTimeOffset / time.Second), DeviceModel: "GTG library probe", SystemVersion: "Go", AppVersion: "development", Language: "en"}
	binary.LittleEndian.PutUint64(cfg.ServerSalt[:], uint64(data.Salt))
	defer clear(cfg.AuthKey)
	defer clear(cfg.APIHash)
	started := time.Now()
	x, err := client.Dial(ctx, cfg)
	if err != nil {
		t.Fatal(safeError(err))
	}
	defer x.Close()
	calls, err := api.NewObjectClient(x)
	if err != nil {
		t.Fatal(err)
	}
	me, err := calls.GetMe(ctx)
	if err != nil {
		t.Fatal(safeError(err))
	}
	if len(me.List()) != 1 {
		t.Fatal("expected one authorized user")
	}
	user, _ := me.List()[0].Object()
	if user == nil || user.Plan().Name != "user" || flag(user, "bot") || number(user, "id") != expected {
		t.Fatal("live user identity mismatch")
	}
	t.Logf("restored live user identity verified in %s", time.Since(started).Round(time.Millisecond))
	if _, err = calls.Invoke(ctx, "help.getNearestDc", nil); err != nil {
		t.Fatal(safeError(err))
	}
	if err = x.PingContext(ctx, uint64(time.Now().UnixNano())); err != nil {
		t.Fatal(safeError(err))
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal("could not verify original session integrity")
	}
	afterHash := sha256.Sum256(after)
	clear(after)
	if beforeHash != afterHash {
		t.Fatal("original session file changed unexpectedly")
	}
	t.Log("read-only user RPC and ping passed; original session file unchanged")
}
