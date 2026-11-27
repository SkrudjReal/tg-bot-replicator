package userclient

import (
	"context"
	"errors"
	"sync"
	"time"
)

type Event struct {
	Cursor  int     `json:"cursor"`
	Kind    string  `json:"kind"`
	Message Message `json:"message"`
}
type Journal struct {
	mu     sync.Mutex
	events []Event
	last   int
	floor  int
	wake   chan struct{}
}

func NewJournal() *Journal { return &Journal{wake: make(chan struct{})} }
func (j *Journal) gap() {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.last++
	j.floor = j.last
	j.events = nil
	close(j.wake)
	j.wake = make(chan struct{})
}
func (j *Journal) add(kind string, m Message) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.last++
	if len(j.events) == 128 {
		copy(j.events, j.events[1:])
		j.events = j.events[:127]
	}
	j.events = append(j.events, Event{j.last, kind, m})
	close(j.wake)
	j.wake = make(chan struct{})
}
func (j *Journal) read(after, limit int) ([]Event, int, <-chan struct{}, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if after < j.floor || after > j.last || len(j.events) > 0 && after < j.events[0].Cursor-1 {
		return nil, j.last, j.wake, errors.New("expired update cursor; read history and take a new cursor")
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
