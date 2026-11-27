// Package bot defines the commands shared by modules and the Telegram adapter.
package bot

import (
	"context"
	"regexp"
	"strings"
	"unicode"
)

type Message struct {
	UserID   int64
	ID       int
	Argument string
}
type Reply struct {
	Text       string
	MiniAppURL string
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
		return Reply{}, false, nil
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
