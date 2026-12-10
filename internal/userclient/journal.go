package userclient

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

type Event struct {
	receivedAt time.Time // Monotonic arrival time is process-local, never persisted.
	Cursor     int       `json:"cursor"`
	Kind       string    `json:"kind"`
	Message    Message   `json:"message"`
	Time       time.Time `json:"time"`
	Chat       string    `json:"chat,omitempty"`
}
type Journal struct {
	needsSeed bool
	mu        sync.Mutex
	events    []Event
	last      int
	floor     int
	wake      chan struct{}
	path      string
	chat      string
	fault     error
	current   map[int]Message
}

func NewJournal() *Journal { return &Journal{wake: make(chan struct{}), current: map[int]Message{}} }

// OpenJournal restores the cursor and materialized messages before accepting updates.
func OpenJournal(path, chat string) (*Journal, error) {
	j := NewJournal()
	j.path = path
	j.chat = chat
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if err = f.Chmod(0600); err != nil {
		return nil, err
	}
	scan := bufio.NewScanner(f)
	scan.Buffer(make([]byte, 4096), 2<<20)
	for scan.Scan() {
		var e Event
		if err = json.Unmarshal(scan.Bytes(), &e); err != nil {
			return nil, errors.New("invalid event journal; repair incomplete last record before startup")
		}
		if e.Cursor <= j.last {
			return nil, errors.New("non-monotonic event journal")
		}
		j.last = e.Cursor
		j.apply(e)
		j.retain(e)
	}
	return j, scan.Err()
}
func (j *Journal) retain(e Event) {
	if len(j.events) == 128 {
		j.events = j.events[1:]
	}
	j.events = append(j.events, e)
}
func (j *Journal) apply(e Event) {
	switch e.Kind {
	case "gap":
		j.current = map[int]Message{}
		j.floor = e.Cursor
		j.needsSeed = true
	case "recovered":
		j.needsSeed = false
	case "delete":
		delete(j.current, e.Message.ID)
	case "new", "edit", "seed":
		j.current[e.Message.ID] = e.Message
	}
}
func (j *Journal) append(kind string, m Message) {
	if j.fault != nil {
		return
	}
	now := time.Now()
	e := Event{receivedAt: now, Cursor: j.last + 1, Kind: kind, Message: m, Time: now.UTC(), Chat: j.chat}
	if j.path != "" {
		f, err := os.OpenFile(j.path, os.O_APPEND|os.O_WRONLY, 0600)
		if err == nil {
			var st os.FileInfo
			st, err = f.Stat()
			if err == nil && st.Size() > 64<<20 {
				err = errors.New("event journal reached 64 MiB; archive and restart explicitly")
			}
		}
		if err == nil {
			err = json.NewEncoder(f).Encode(e)
		}
		if err == nil {
			err = f.Sync()
		}
		if f != nil {
			closeErr := f.Close()
			if err == nil {
				err = closeErr
			}
		}
		if err != nil {
			j.fault = err
			close(j.wake)
			j.wake = make(chan struct{})
			return
		}
	}
	j.last = e.Cursor
	j.apply(e)
	j.retain(e)
	close(j.wake)
	j.wake = make(chan struct{})
}
func (j *Journal) snapshot() ([]Message, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.fault != nil {
		return nil, j.fault
	}
	if j.needsSeed {
		return nil, errors.New("snapshot invalid after update gap; recover with latest get_history and take its cursor")
	}
	list := []Message{}
	for _, m := range j.current {
		list = append(list, m)
	}
	sort.Slice(list, func(a, b int) bool { return list[a].ID < list[b].ID })
	return list, nil
}

// Latest history repairs an explicit gap only. Concurrent updates prevent a
// stale history response from overwriting edits/deletes received in flight.
func (j *Journal) recoverSnapshot(before int, messages []Message) (int, bool, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.fault != nil {
		return j.last, false, j.fault
	}
	if !j.needsSeed {
		return j.last, false, nil
	}
	if j.last != before {
		return j.last, false, errors.New("updates arrived during history recovery; review and request fresh history")
	}
	for _, m := range messages {
		if !m.Out && m.ID > 0 {
			j.append("seed", m)
			if j.fault != nil {
				return j.last, false, j.fault
			}
		}
	}
	j.append("recovered", Message{})
	return j.last, j.fault == nil, j.fault
}
func (j *Journal) remove(ids []int) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, id := range ids {
		if _, ok := j.current[id]; ok {
			j.append("delete", Message{ID: id})
		}
	}
}
func (j *Journal) gap() {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.append("gap", Message{})
}
func (j *Journal) add(kind string, m Message) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.append(kind, m)
}
func (j *Journal) read(after, limit int) ([]Event, int, <-chan struct{}, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.fault != nil {
		return nil, j.last, j.wake, j.fault
	}
	if after < j.floor || after > j.last {
		return nil, j.last, j.wake, errors.New("expired update cursor; read history and take a new cursor")
	}
	if len(j.events) > 0 && after < j.events[0].Cursor-1 {
		if j.path == "" {
			return nil, j.last, j.wake, errors.New("expired update cursor; take a new cursor")
		}
		f, err := os.Open(j.path)
		if err != nil {
			return nil, j.last, j.wake, err
		}
		defer f.Close()
		result := []Event{}
		scan := bufio.NewScanner(f)
		scan.Buffer(make([]byte, 4096), 2<<20)
		for scan.Scan() {
			var e Event
			if err := json.Unmarshal(scan.Bytes(), &e); err != nil {
				return nil, j.last, j.wake, err
			}
			if e.Cursor > after {
				result = append(result, e)
				if len(result) == limit {
					break
				}
			}
		}
		return result, j.last, j.wake, scan.Err()
	}
	events := []Event{}
	for _, e := range j.events {
		if e.Cursor > after {
			events = append(events, e)
			if len(events) == limit {
				break
			}
		}
	}
	return events, j.last, j.wake, nil
}
func (j *Journal) cursor() int { j.mu.Lock(); defer j.mu.Unlock(); return j.last }
func (j *Journal) wait(ctx context.Context, after, minID int, timeout time.Duration) (any, error) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		events, last, wake, err := j.read(after, 128)
		if err != nil {
			return nil, err
		}
		for _, e := range events {
			if minID == 0 || e.Message.ID > minID {
				return e, nil
			}
		}
		after = last
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
			return map[string]any{"timeout": true, "cursor": after}, nil
		case <-wake:
		}
	}
}
