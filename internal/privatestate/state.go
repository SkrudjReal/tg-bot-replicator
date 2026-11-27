package privatestate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"github.com/gotd/td/session"
)

// A directory lock lasts until the descriptor closes, including after a crash.
func Lock(dir string) (*os.File, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("STATE_DIR must be a private directory (0700)")
	}
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("cannot lock STATE_DIR: %w", err)
	}
	return f, nil
}

// Rename a private sibling file into place so readers always see a whole session.
type SessionFile string

func (s SessionFile) LoadSession(context.Context) ([]byte, error) {
	b, err := os.ReadFile(string(s))
	if errors.Is(err, os.ErrNotExist) {
		return nil, session.ErrNotFound
	}
	return b, err
}

func (s SessionFile) StoreSession(_ context.Context, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(string(s)), ".session-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), string(s))
}
