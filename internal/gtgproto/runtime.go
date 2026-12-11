// Package gtgproto connects the shared bot modules to the GTG MTProto client.
package gtgproto

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"path/filepath"
	"regexp"
	"strconv"
	"time"

	"github.com/i-execute/GTG/api"
	"github.com/i-execute/GTG/client"
	"github.com/i-execute/GTG/core"
	"github.com/i-execute/GTG/schema"
	"github.com/i-execute/GTG/session"
	"tg-bot-replicator/internal/bot"
	"tg-bot-replicator/internal/config"
	"tg-bot-replicator/internal/privatestate"
)

type runtime struct {
	api      *client.Client
	data     *storage
	commands bot.Commands
	render   renderer
	botID    int64
	username string
}

// Seed addresses are used only for a fresh handshake/DC migration. Accepted TL
// methods and constructors always come from the schema. GTG_ENDPOINT overrides
// the seed for an explicit deployment/test endpoint.
func endpoint(dc int) string {
	return map[int]string{1: "149.154.175.50:443", 2: "149.154.167.50:443", 3: "149.154.175.100:443", 4: "149.154.167.91:443", 5: "91.108.56.130:443"}[dc]
}

func connect(ctx context.Context, c config.Config, data *storage, loader *schema.Loader) (*client.Client, string, error) {
	dc := c.GTGDC
	if dc == 0 {
		dc = 2
	}
	if data.account.DCID != 0 {
		dc = int(data.account.DCID)
	}
	for migration := 0; migration < 5; migration++ {
		address := endpoint(dc)
		if c.GTGEndpoint != "" {
			address = c.GTGEndpoint
		}
		cfg := client.Config{Endpoint: address, DC: dc, Transport: client.Intermediate, APIID: c.APIID, APIHash: []byte(c.APIHash), UpdateBuffer: 256, SchemaLoader: loader, DeviceModel: "TG Bot Replicator", SystemVersion: "Go", AppVersion: "0.1", Language: "en"}
		if len(data.account.AuthKey) != 0 {
			cfg.AuthKey = append([]byte(nil), data.account.AuthKey...)
			cfg.ServerSalt = data.account.ServerSalt
			cfg.TimeOffset = data.account.TimeOffset
		} else {
			var err error
			var fresh client.AuthKeyResult
			fresh, err = client.CreateAuthKey(ctx, cfg.Endpoint, cfg.Transport, false, cfg.DC)
			if err == nil {
				cfg.AuthKey = append([]byte(nil), fresh.AuthKey...)
				cfg.ServerSalt = fresh.ServerSalt
				cfg.TimeOffset = fresh.TimeOffset
			}
			fresh.Clear()
			if err != nil {
				clear(cfg.APIHash)
				return nil, "", err
			}
		}
		x, err := client.Dial(ctx, cfg)
		if err != nil {
			clear(cfg.AuthKey)
			clear(cfg.APIHash)
			return nil, "", err
		}
		calls, _ := api.NewObjectClient(x)
		self, err := calls.GetMe(ctx)
		if client.IsSessionInvalid(err) {
			_, err = calls.AuthorizeBot(ctx, c.APIID, c.APIHash, c.BotToken)
			if err == nil {
				self, err = calls.GetMe(ctx)
			}
		}
		var rpc *client.RPCError
		if errors.As(err, &rpc) && rpc.MigrateDC > 0 && c.GTGEndpoint == "" {
			_ = x.Close()
			clear(cfg.AuthKey)
			clear(cfg.APIHash)
			clear(data.account.AuthKey)
			data.account.AuthKey = nil
			dc = rpc.MigrateDC
			continue
		}
		if err != nil {
			_ = x.Close()
			clear(cfg.AuthKey)
			clear(cfg.APIHash)
			return nil, "", err
		}
		users := self.List()
		if len(users) != 1 {
			_ = x.Close()
			clear(cfg.AuthKey)
			clear(cfg.APIHash)
			return nil, "", errors.New("GTG self identity missing")
		}
		user, _ := users[0].Object()
		if user == nil || !flag(user, "bot") || number(user, "id") != c.BotID {
			_ = x.Close()
			clear(cfg.AuthKey)
			clear(cfg.APIHash)
			return nil, "", errors.New("GTG session belongs to a different account")
		}
		clear(data.account.AuthKey)
		data.account.AuthKey = append([]byte(nil), cfg.AuthKey...)
		data.account.AuthKeyID, _ = core.AuthorizationKeyID(cfg.AuthKey)
		clear(cfg.AuthKey)
		clear(cfg.APIHash)
		host, port, _ := net.SplitHostPort(address)
		portNumber, _ := strconv.ParseUint(port, 10, 16)
		data.account.Kind = session.BotAccount
		data.account.DCID = int32(dc)
		data.account.DCs = []session.DC{{ID: int32(dc), Address: host, Port: uint16(portNumber)}}
		data.account.UserID = c.BotID
		data.account.APIID = int32(c.APIID)
		data.account.Layer = int32(x.ActiveLayer())
		data.account.ServerSalt, data.account.TimeOffset, _ = x.SessionState()
		if err = data.save(); err != nil {
			_ = x.Close()
			return nil, "", err
		}
		return x, text(user, "username"), nil
	}
	return nil, "", errors.New("GTG authorization exceeded DC migration limit")
}

func Run(ctx context.Context, c config.Config, commands bot.Commands, ready func(bool)) error {
	ready(false)
	lock, err := privatestate.Lock(c.StateDir)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = awaitFloodWait(ctx, c.StateDir); err != nil {
		return err
	}
	data, err := openStorage(c.StateDir)
	if err != nil {
		return err
	}
	defer data.close()
	if data.account.UserID != 0 && data.account.UserID != c.BotID {
		return errors.New("GTG state belongs to a different bot")
	}
	store, err := schema.NewDesktop(schema.DesktopOptions{Dir: filepath.Join(c.StateDir, "schema")})
	if err != nil {
		return err
	}
	mode := c.GTGSchemaMode
	if mode == "" {
		mode = "track"
	}
	loader, err := schema.NewLoader(schema.LoaderOptions{Mode: schema.Mode(mode), Store: store})
	if err != nil {
		return err
	}
	for backoff := time.Second; ; backoff = min(backoff*2, 30*time.Second) {
		ready(false)
		x, username, err := connect(ctx, c, data, loader)
		if err == nil {
			accepted := loader.Current()
			slog.Info("GTG schema accepted", "layer", accepted.Layer, "warnings", len(accepted.Report.Warnings))
			if len(accepted.Report.Warnings) > 0 {
				slog.Warn("GTG schema fallback/cache warning; inspect the loader report", "layer", accepted.Layer)
			}
			r := &runtime{api: x, data: data, commands: commands, botID: c.BotID, username: username}
			r.render.api = x
			err = r.recover(ctx)
			if err == nil {
				err = r.syncMenu(ctx)
			}
			if err == nil {
				ready(true)
				err = x.RunUpdates(ctx, r.handle)
			}
			ready(false)
			data.account.ServerSalt, data.account.TimeOffset, _ = x.SessionState()
			saveErr := data.save()
			_ = x.Close()
			if saveErr != nil {
				return safeError(saveErr)
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if checkpointErr := recordFloodWait(c.StateDir, err); checkpointErr != nil {
			return fmt.Errorf("persist GTG flood checkpoint: %w", safeError(checkpointErr))
		}
		var network net.Error
		if !errors.As(err, &network) && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, client.ErrUpdatesOverflow) {
			return safeError(err)
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func safeError(err error) error {
	var service *client.BadMessageError
	if errors.As(err, &service) {
		return fmt.Errorf("GTG service retry limit (code=%d); inspect private connection state", service.Code)
	}
	var transport *client.TransportError
	if errors.As(err, &transport) {
		return fmt.Errorf("GTG transport status %d; explicit connection/session review required", transport.Code)
	}
	var rpc *client.RPCError
	if errors.As(err, &rpc) {
		kind := rpc.Message
		if !regexp.MustCompile(`^[A-Z0-9_]+$`).MatchString(kind) {
			kind = "REJECTED"
		}
		return fmt.Errorf("GTG RPC %s (code=%d wait_seconds=%d)", kind, rpc.Code, rpc.FloodWait)
	}
	return fmt.Errorf("GTG runtime failed (%T); inspect private state and connectivity", err)
}

// rawSchemaError retains unsupported future update payloads for owner review.
func (r *runtime) handle(ctx context.Context, event *client.ObjectResult) error {
	if event.DecodeError() != nil || event.Unknown() != nil {
		if len(event.Raw()) > 0 {
			_ = privatestate.File(filepath.Join(filepath.Dir(r.data.path), "gtg-unknown-event.tl")).StoreSession(ctx, event.Raw())
		}
		return errors.New("GTG received an unsupported schema event; refresh schema before replay")
	}
	if err := r.apply(ctx, event.Object()); err != nil {
		return err
	}
	return r.data.save()
}
