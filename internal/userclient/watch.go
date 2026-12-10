package userclient

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/gotd/td/tg"
	"os"
	"path/filepath"
	"strings"
	"tg-bot-replicator/internal/agentmcp"
	"time"
)

func (j *Journal) batch(ctx context.Context, cursor, limit int, wait time.Duration) (any, error) {
	if limit < 1 || limit > 100 {
		return nil, errors.New("limit must be 1..100")
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		events, last, wake, err := j.read(cursor, limit)
		if err != nil {
			return nil, err
		}
		if len(events) > 0 {
			return Object{"events": events, "cursor": events[len(events)-1].Cursor, "latest_cursor": last}, nil
		}
		if wait <= 0 {
			return Object{"events": events, "cursor": cursor, "latest_cursor": last}, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
			return Object{"events": []Event{}, "cursor": cursor, "latest_cursor": last, "timeout": true}, nil
		case <-wake:
		}
	}
}
func (s *Service) watchCall(ctx context.Context, name string, a agentmcp.Args) (any, error) {
	s.watchMu.Lock()
	defer s.watchMu.Unlock()
	if s.watches == nil {
		s.watches = map[string]*Service{}
	}
	if name == "list_watches" {
		rows := []Object{s.watchInfo()}
		for _, c := range s.watches {
			rows = append(rows, c.watchInfo())
		}
		return rows, nil
	}
	if name == "unwatch_chat" {
		c := s.watches[a.Chat]
		if c == nil {
			return nil, errors.New("selected watch not found")
		}
		delete(s.watches, a.Chat)
		if err := s.saveWatches(); err != nil {
			s.watches[a.Chat] = c
			return nil, err
		}
		s.watchMu.Unlock()
		c.jobMu.Lock()
		job := c.job
		c.jobMu.Unlock()
		if job != nil {
			job.Stop()
		}
		s.watchMu.Lock()
		return Object{"removed": a.Chat}, nil
	}
	target := strings.TrimPrefix(a.Username, "@")
	if !username.MatchString(target) {
		return nil, errors.New("valid bot username required")
	}
	result, err := s.api.ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{Username: target})
	if err != nil {
		return nil, err
	}
	peer, ok := result.Peer.(*tg.PeerUser)
	if !ok {
		return nil, errors.New("watch must be a private bot dialog")
	}
	if peer.UserID == s.target.ID {
		return s.watchInfo(), nil
	}
	key := decimal(peer.UserID)
	if c := s.watches[key]; c != nil {
		return c.watchInfo(), nil
	}
	if len(s.watches) >= 16 {
		return nil, errors.New("maximum 16 additional watched dialogs")
	}
	for _, item := range result.Users {
		u, ok := item.(*tg.User)
		if !ok || u.ID != peer.UserID || !u.Bot || u.Min {
			continue
		}
		dir := filepath.Join(s.dir, "chats", key)
		journal, err := OpenJournal(filepath.Join(dir, "events.jsonl"), key)
		if err != nil {
			return nil, err
		}
		journal.gap()
		child := &Service{client: s.client, api: s.api, self: s.self, target: u, dir: dir, events: journal, inline: map[int64]map[string]bool{}, lifetime: s.lifetime}
		child.sourceRoot = s
		if err := child.restoreExploration(); err != nil {
			return nil, err
		}
		s.watches[key] = child
		if err := s.saveWatches(); err != nil {
			delete(s.watches, key)
			return nil, err
		}
		return child.watchInfo(), nil
	}
	return nil, errors.New("watch requires an accessible bot identity")
}
func (s *Service) saveWatches() error {
	if s.restoringWatches {
		return nil
	}
	names := []string{}
	for _, c := range s.watches {
		names = append(names, identity(c.target)["username"].(string))
	}
	data, err := json.Marshal(names)
	if err != nil {
		return err
	}
	path := filepath.Join(s.dir, "watches.json")
	if err = os.WriteFile(path+".tmp", data, 0600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}
func (s *Service) restoreWatches(ctx context.Context) error {
	s.restoringWatches = true
	defer func() { s.restoringWatches = false }()
	data, err := os.ReadFile(filepath.Join(s.dir, "watches.json"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var names []string
	if err = json.Unmarshal(data, &names); err != nil {
		return err
	}
	for _, name := range names {
		if _, err = s.watchCall(ctx, "watch_chat", agentmcp.Args{Username: name}); err != nil {
			return err
		}
	}
	return nil
}
func (s *Service) watchInfo() Object {
	return Object{"chat": decimal(s.target.ID), "identity": identity(s.target), "journal": s.events.path, "cursor": s.events.cursor()}
}
