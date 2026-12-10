package gtgproto

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/i-execute/GTG/client"
	"tg-bot-replicator/internal/privatestate"
)

// Persist the server's deadline before returning a failed operation. A service
// restart must not turn a FLOOD_WAIT into a new authorization or RPC attempt.
// We deliberately do not replay arbitrary application handlers after this error.
type floodCheckpoint struct {
	Until int64 `json:"until_unix"`
}

func readFloodWait(dir string) (floodCheckpoint, error) {
	path := filepath.Join(dir, "gtg-floodwait.json")
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return floodCheckpoint{}, nil
	}
	if err != nil {
		return floodCheckpoint{}, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 1024 {
		return floodCheckpoint{}, errors.New("GTG flood checkpoint must be a private regular file of at most 1 KiB")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return floodCheckpoint{}, err
	}
	var checkpoint floodCheckpoint
	if json.Unmarshal(data, &checkpoint) != nil || checkpoint.Until < 0 {
		return floodCheckpoint{}, errors.New("invalid GTG flood checkpoint")
	}
	return checkpoint, nil
}

func recordFloodWait(dir string, err error) error {
	var rpc *client.RPCError
	if !errors.As(err, &rpc) || rpc.FloodWait <= 0 {
		return nil
	}
	checkpoint, readErr := readFloodWait(dir)
	if readErr != nil {
		return readErr
	}
	// Round up so subsecond receipt time never shortens the required wait.
	now := time.Now().Unix() + 1
	until := int64(math.MaxInt64)
	if int64(rpc.FloodWait) <= math.MaxInt64-now {
		until = now + int64(rpc.FloodWait)
	}
	checkpoint.Until = max(checkpoint.Until, until)
	data, err := json.Marshal(checkpoint)
	if err != nil {
		return err
	}
	return privatestate.File(filepath.Join(dir, "gtg-floodwait.json")).StoreSession(nil, data)
}

func awaitFloodWait(ctx context.Context, dir string) error {
	checkpoint, err := readFloodWait(dir)
	if err != nil {
		return err
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		now := time.Now().Unix()
		if checkpoint.Until <= now {
			return nil
		}
		// Daily chunks avoid duration/time.Unix overflow for a large server wait.
		remaining := time.Duration(min(checkpoint.Until-now, 86400)) * time.Second
		timer := time.NewTimer(remaining)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}
