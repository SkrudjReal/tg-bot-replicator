// Package bot defines the commands shared by modules and the Telegram adapter.
package bot

import (
	"context"
	"regexp"
	"strings"
	"unicode"
)

type Message struct {
	UserID      int64
	ID          int
	Argument    string
	FirstName   string
	BotUsername string
}
type Reply struct {
	Text          string
	MiniAppURL    string
	Entities      []Entity
	Keyboard      [][]Button
	Photo         []byte
	Edit          bool
	CallbackText  string
	CallbackAlert bool
	NoUpdate      bool
}
type Entity struct {
	Type       string `json:"type"`
	Offset     int    `json:"offset"`
	Length     int    `json:"length"`
	DocumentID string `json:"document_id,omitempty"`
	URL        string `json:"url,omitempty"`
}
type Button struct {
	Style      *ButtonStyle `json:"style,omitempty"`
	Text       string       `json:"text"`
	Type       string       `json:"type"`
	DataBase64 string       `json:"data_base64,omitempty"`
	URL        string       `json:"url,omitempty"`
}
type ButtonStyle struct {
	BgPrimary bool   `json:"bg_primary,omitempty"`
	BgDanger  bool   `json:"bg_danger,omitempty"`
	BgSuccess bool   `json:"bg_success,omitempty"`
	Icon      string `json:"icon,omitempty"`
}

func (c Commands) OnText(fn Handler)     { c["#text"] = fn }
func (c Commands) OnCallback(fn Handler) { c["#callback"] = fn }
func (c Commands) Callback(ctx context.Context, msg Message) (Reply, bool, error) {
	fn := c["#callback"]
	if fn == nil {
		return Reply{}, false, nil
	}
	r, err := fn(ctx, msg)
	return r, true, err
}

type Handler func(context.Context, Message) (Reply, error)
type Commands map[string]Handler

var commandName = regexp.MustCompile("^[a-z0-9_]{1,32}$")

// Handle registers one command during startup. Conflicts are programming errors.
func (c Commands) Handle(name string, fn Handler) {
	if !commandName.MatchString(name) || fn == nil || c[name] != nil {
		panic("invalid or duplicate bot command: " + name)
	}
	c[name] = fn
}

func (c Commands) Dispatch(ctx context.Context, username, text string, msg Message) (Reply, bool, error) {
	if !strings.HasPrefix(text, "/") {
		fn := c["#text"]
		if fn == nil {
			return Reply{}, false, nil
		}
		msg.Argument = text
		r, err := fn(ctx, msg)
		return r, true, err
	}
	cmd := text[1:]
	if i := strings.IndexFunc(cmd, unicode.IsSpace); i >= 0 {
		msg.Argument = strings.TrimSpace(cmd[i:])
		cmd = cmd[:i]
	}
	name, target, addressed := strings.Cut(cmd, "@")
	if addressed && (target == "" || !strings.EqualFold(target, username)) {
		return Reply{}, false, nil
	}
	handler := c[name]
	if handler == nil {
		return Reply{}, false, nil
	}
	reply, err := handler(ctx, msg)
	return reply, true, err
}
