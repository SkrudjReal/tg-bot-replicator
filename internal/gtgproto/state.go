package gtgproto

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/i-execute/GTG/session"
	"tg-bot-replicator/internal/privatestate"
)

type storage struct {
	path       string
	store      *session.Store
	credential session.Credential
	account    session.Account
	done       []int64
	hashes     map[int64]int64
	names      map[int64]string
}

func openStorage(dir string) (*storage, error) {
	keyPath := filepath.Join(dir, "gtg.key")
	if _, err := os.Lstat(keyPath); errors.Is(err, os.ErrNotExist) {
		key := make([]byte, 32)
		if _, err = rand.Read(key); err != nil {
			return nil, err
		}
		f, err := os.OpenFile(keyPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			clear(key)
			return nil, err
		}
		_, err = f.Write(key)
		clear(key)
		if err == nil {
			err = f.Sync()
		}
		closeErr := f.Close()
		if err == nil {
			err = closeErr
		}
		if err != nil {
			return nil, err
		}
	}
	info, err := os.Lstat(keyPath)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() != 32 {
		return nil, errors.New("GTG key must be a private regular 32-byte file")
	}
	key, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	credential, err := session.NewRawCredential(key)
	if err != nil {
		return nil, err
	}
	x := &storage{path: filepath.Join(dir, "gtg.session"), credential: credential, hashes: map[int64]int64{}, names: map[int64]string{}}
	info, err = os.Lstat(x.path)
	if errors.Is(err, os.ErrNotExist) {
		x.store = session.NewStore()
		return x, nil
	}
	if err != nil {
		x.close()
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		x.close()
		return nil, errors.New("GTG session must be a private regular file")
	}
	x.store, err = session.LoadFile(x.path, credential)
	if err != nil {
		x.close()
		return nil, errors.New("GTG session could not be decrypted")
	}
	_, x.account, err = x.store.Active()
	if err != nil {
		x.close()
		return nil, err
	}
	for _, p := range x.account.Peers {
		if p.Kind == "user" {
			x.hashes[p.ID] = p.AccessHash
		}
	}
	callbackPath := filepath.Join(dir, "gtg-callbacks.json")
	if info, e := os.Lstat(callbackPath); e == nil {
		if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 128<<10 {
			x.close()
			return nil, errors.New("GTG callback checkpoint must be private and at most 128 KiB")
		}
	} else if !errors.Is(e, os.ErrNotExist) {
		x.close()
		return nil, e
	}
	if data, e := os.ReadFile(callbackPath); e == nil {
		if e = json.Unmarshal(data, &x.done); e != nil {
			x.close()
			return nil, errors.New("invalid GTG callback checkpoint")
		}
	} else if !errors.Is(e, os.ErrNotExist) {
		x.close()
		return nil, e
	}
	if len(x.done) > 4096 {
		x.close()
		return nil, errors.New("GTG callback checkpoint exceeds limit")
	}
	return x, nil
}

func (s *storage) save() error {
	s.account.Peers = nil
	for id, hash := range s.hashes {
		s.account.Peers = append(s.account.Peers, session.Peer{ID: id, AccessHash: hash, Kind: "user"})
	}
	if err := s.store.Put("bot", s.account); err != nil {
		return err
	}
	if err := session.SaveFile(s.path, s.store, s.credential); err != nil {
		return err
	}
	data, err := json.Marshal(s.done)
	if err != nil {
		return err
	}
	return privatestate.File(filepath.Join(filepath.Dir(s.path), "gtg-callbacks.json")).StoreSession(nil, data)
}

func (s *storage) close() {
	if s == nil {
		return
	}
	s.account.Destroy()
	s.credential.Destroy()
	if s.store != nil {
		s.store.Destroy()
	}
}
func (s *storage) seen(id int64) bool {
	for _, old := range s.done {
		if old == id {
			return true
		}
	}
	return false
}
func (s *storage) mark(id int64) {
	s.done = append(s.done, id)
	if len(s.done) > 4096 {
		s.done = s.done[len(s.done)-4096:]
	}
}
