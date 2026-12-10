// Package gotdstate adapts private files to gotd's session sentinel without
// making other transports import gotd's generated Telegram API.
package gotdstate

import (
	"context"
	"errors"
	"os"

	"github.com/gotd/td/session"
	"tg-bot-replicator/internal/privatestate"
)

type SessionFile string

func (f SessionFile) LoadSession(ctx context.Context) ([]byte, error) {
	data, err := privatestate.File(f).LoadSession(ctx)
	if errors.Is(err, os.ErrNotExist) {
		return nil, session.ErrNotFound
	}
	return data, err
}
func (f SessionFile) StoreSession(ctx context.Context, data []byte) error {
	return privatestate.File(f).StoreSession(ctx, data)
}
