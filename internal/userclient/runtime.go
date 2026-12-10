package userclient

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"golang.org/x/sync/errgroup"
	"golang.org/x/term"
	"tg-bot-replicator/internal/agentmcp"
	"tg-bot-replicator/internal/gotdstate"
	"tg-bot-replicator/internal/privatestate"
)

type Config struct {
	LunaKeyFile                       string
	APIID                             int
	APIHash, Addr, Token, Target, Dir string
}

var username = regexp.MustCompile("^[A-Za-z][A-Za-z0-9_]{0,31}$")

func Load(serve bool) (Config, error) {
	c := Config{APIHash: os.Getenv("TG_API_HASH"), Addr: os.Getenv("MCP_ADDR"), Token: os.Getenv("MCP_TOKEN"), Target: strings.TrimPrefix(os.Getenv("MCP_TARGET"), "@"), Dir: os.Getenv("MCP_STATE_DIR")}
	if c.Dir == "" {
		c.Dir = ".mcp-state"
	}
	path, err := filepath.Abs(c.Dir)
	if err != nil {
		return c, err
	}
	c.Dir = path
	c.LunaKeyFile = os.Getenv("MCP_LUNA_KEY_FILE")
	id, err := strconv.ParseInt(os.Getenv("TG_API_ID"), 10, 32)
	if err != nil || id <= 0 {
		return c, errors.New("TG_API_ID must be a positive integer")
	}
	c.APIID = int(id)
	hash, err := hex.DecodeString(c.APIHash)
	if err != nil || len(hash) != 16 {
		return c, errors.New("invalid TG_API_HASH")
	}
	if !serve {
		return c, nil
	}
	if !username.MatchString(c.Target) {
		return c, errors.New("MCP_TARGET must identify one Telegram bot by username")
	}
	if len(c.Token) < 32 || strings.ContainsAny(c.Token, " \t\r\n") {
		return c, errors.New("MCP_TOKEN requires at least 32 non-whitespace characters")
	}
	if c.Addr == "" {
		c.Addr = "127.0.0.1:18769"
	}
	addr, err := netip.ParseAddrPort(c.Addr)
	if err != nil || !addr.Addr().IsLoopback() {
		return c, errors.New("MCP_ADDR must use a numeric loopback IP and port")
	}
	return c, nil
}

type bridge struct {
	current   atomic.Pointer[Service]
	connected atomic.Bool
}

func (b *bridge) ready() bool { return b.connected.Load() && b.current.Load() != nil }
func (b *bridge) Call(ctx context.Context, name string, a agentmcp.Args) (any, error) {
	s := b.current.Load()
	if s == nil {
		return nil, errors.New("Telegram session unavailable")
	}
	return s.Call(ctx, name, a)
}

type notice string

func (n notice) Error() string { return string(n) }

func Run(ctx context.Context, c Config, login bool) error {
	luna, err := loadLuna(c.LunaKeyFile)
	if err != nil {
		return err
	}
	lock, err := privatestate.Lock(c.Dir)
	if err != nil {
		return err
	}
	defer lock.Close()
	path := filepath.Join(c.Dir, "session.json")
	fi, err := os.Lstat(path)
	switch {
	case errors.Is(err, os.ErrNotExist) && login:
	case errors.Is(err, os.ErrNotExist):
		return errors.New("user session missing; run tg-mcp login")
	case err != nil:
		return err
	case !fi.Mode().IsRegular() || fi.Mode().Perm()&0077 != 0:
		return errors.New("session.json must be a private regular file (0600)")
	}
	b := &bridge{}
	client := telegram.NewClient(c.APIID, c.APIHash, telegram.Options{
		SessionStorage: gotdstate.SessionFile(path),
		NoUpdates:      login,
		OnConnectionState: func(state telegram.ConnectionState) {
			wasReady := b.connected.Swap(state == telegram.ConnectionStateReady)
			if wasReady && state != telegram.ConnectionStateReady {
				if s := b.current.Load(); s != nil {
					s.events.gap()
					s.watchMu.Lock()
					for _, child := range s.watches {
						child.events.gap()
					}
					s.watchMu.Unlock()
				}
			}
		},
		UpdateHandler: telegram.UpdateHandlerFunc(func(_ context.Context, u tg.UpdatesClass) error {
			if s := b.current.Load(); s != nil {
				s.observe(u)
			}
			return nil
		}),
	})
	runTelegram := func(ctx context.Context) error {
		err := client.Run(ctx, func(ctx context.Context) error {
			status, err := client.Auth().Status(ctx)
			if err != nil {
				return err
			}
			if !status.Authorized {
				if !login {
					return notice("user authorization expired; run tg-mcp login")
				}
				tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
				if err != nil {
					return notice("login requires an interactive terminal")
				}
				defer tty.Close()
				if err := auth.NewFlow(prompts{tty}, auth.SendCodeOptions{}).Run(ctx, client.Auth()); err != nil {
					return err
				}
				status, err = client.Auth().Status(ctx)
				if err != nil {
					return err
				}
			}
			if !status.Authorized || status.User == nil || status.User.Bot {
				return notice("a signed-in Telegram user account is required")
			}
			if login {
				fmt.Fprintln(os.Stderr, "User session ready.")
				return nil
			}
			resolved, err := client.API().ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{Username: c.Target})
			if err != nil {
				return err
			}
			p, ok := resolved.Peer.(*tg.PeerUser)
			if !ok {
				return notice("MCP_TARGET must resolve to a bot")
			}
			for _, entry := range resolved.Users {
				u, ok := entry.(*tg.User)
				if !ok || u.Min || u.ID != p.UserID || !u.Bot {
					continue
				}
				s := &Service{client: client, api: client.API(), self: status.User, target: u, events: NewJournal(), dir: c.Dir, inline: map[int64]map[string]bool{}}
				if luna != nil {
					s.decider = luna
				}
				journal, err := OpenJournal(filepath.Join(c.Dir, "chats", decimal(u.ID), "events.jsonl"), decimal(u.ID))
				if err != nil {
					return err
				}
				s.events = journal
				s.lifetime = ctx
				// A restart cannot prove that no updates were missed while offline.
				s.events.gap()
				if err := s.restoreExploration(); err != nil {
					return err
				}
				if err := s.restoreWatches(ctx); err != nil {
					return err
				}
				b.current.Store(s)
				defer b.current.Store(nil)
				<-ctx.Done()
				return ctx.Err()
			}
			return notice("MCP_TARGET is not an accessible Telegram bot")
		})
		if ctx.Err() != nil && (err == nil || errors.Is(err, context.Canceled)) {
			return nil
		}
		if err == nil {
			return nil
		}
		var msg notice
		if errors.As(err, &msg) {
			return msg
		}
		if rpc, ok := tgerr.As(err); ok {
			return fmt.Errorf("Telegram %s (%d); retry_after_seconds=%d", rpc.Type, rpc.Code, rpc.Argument)
		}
		return errors.New("Telegram session or connection failed; check the private session and API application credentials")
	}
	if login {
		return runTelegram(ctx)
	}
	ln, err := net.Listen("tcp", c.Addr)
	if err != nil {
		return err
	}
	g, groupCtx := errgroup.WithContext(ctx)
	srv := &http.Server{Handler: agentmcp.Handler(c.Token, b, b.ready), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 75 * time.Second, IdleTimeout: time.Minute, MaxHeaderBytes: 32 << 10, BaseContext: func(net.Listener) context.Context { return groupCtx }}
	g.Go(func() error {
		err := srv.Serve(ln)
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	})
	g.Go(func() error {
		err := runTelegram(groupCtx)
		if err == nil && groupCtx.Err() == nil {
			return errors.New("Telegram client stopped")
		}
		return err
	})
	g.Go(func() error {
		<-groupCtx.Done()
		drain, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(drain); err != nil {
			_ = srv.Close()
			return err
		}
		return nil
	})
	return g.Wait()
}

type prompts struct{ tty *os.File }

func (p prompts) secret(label string) (string, error) {
	fmt.Fprint(p.tty, label)
	b, err := term.ReadPassword(int(p.tty.Fd()))
	fmt.Fprintln(p.tty)
	return string(b), err
}
func (p prompts) Phone(context.Context) (string, error) { return p.secret("Phone (+country code): ") }
func (p prompts) Password(context.Context) (string, error) {
	return p.secret("Telegram 2FA password: ")
}
func (p prompts) Code(context.Context, *tg.AuthSentCode) (string, error) {
	return p.secret("Telegram login code: ")
}
func (prompts) SignUp(context.Context) (auth.UserInfo, error) {
	return auth.UserInfo{}, notice("sign in with an existing Telegram user")
}
func (prompts) AcceptTermsOfService(context.Context, tg.HelpTermsOfService) error {
	return notice("sign in with an existing Telegram user")
}
