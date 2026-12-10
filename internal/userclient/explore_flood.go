package userclient

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"time"
)

// A FloodWait is a definitive rejection. Only an explicit resume after its
// recorded deadline may retry it; a restart never restarts the delay or bypasses it.
func floodRetryTime(path, reason string) (time.Time, error) {
	match := regexp.MustCompile(`^Telegram FLOOD_WAIT retry_after_seconds=([0-9]+);`).FindStringSubmatch(reason)
	if len(match) != 2 {
		return time.Time{}, errors.New("missing FloodWait delay")
	}
	seconds, err := strconv.ParseInt(match[1], 10, 32)
	if err != nil || seconds <= 0 {
		return time.Time{}, errors.New("invalid FloodWait delay")
	}
	file, err := os.Open(path)
	if err != nil {
		return time.Time{}, err
	}
	defer file.Close()
	scan := bufio.NewScanner(file)
	scan.Buffer(make([]byte, 4096), 2<<20)
	var until time.Time
	for scan.Scan() {
		var entry struct {
			Error string    `json:"error"`
			Time  time.Time `json:"time"`
		}
		if err := json.Unmarshal(scan.Bytes(), &entry); err != nil {
			return time.Time{}, err
		}
		if entry.Error == reason && !entry.Time.IsZero() {
			until = entry.Time.Add(time.Duration(seconds) * time.Second)
		}
	}
	if err := scan.Err(); err != nil {
		return time.Time{}, err
	}
	if until.IsZero() {
		return until, errors.New("FloodWait timestamp not found; inspect the original trace")
	}
	return until, nil
}
func (e *Exploration) floodDeadlineLocked() (time.Time, error) {
	var latest time.Time
	for _, h := range e.state.Handoffs {
		if !regexp.MustCompile(`^Telegram FLOOD_WAIT `).MatchString(h.Reason) {
			continue
		}
		until, err := floodRetryTime(e.state.Trace, h.Reason)
		if err != nil {
			return latest, err
		}
		if until.After(latest) {
			latest = until
		}
	}
	return latest, nil
}
func (s *Service) checkFloodWait() error {
	root := s.sourceRoot
	if root == nil {
		root = s
	}
	root.watchMu.Lock()
	all := []*Service{root}
	for _, child := range root.watches {
		all = append(all, child)
	}
	root.watchMu.Unlock()
	for _, service := range all {
		mediaUntil, err := service.mediaDeadline()
		if err != nil {
			return err
		}
		if time.Now().Before(mediaUntil) {
			return fmt.Errorf("FLOOD_WAIT active until %s; no request sent", mediaUntil.UTC().Format(time.RFC3339))
		}
		service.jobMu.Lock()
		job := service.job
		service.jobMu.Unlock()
		if job == nil {
			continue
		}
		job.mu.Lock()
		until, err := job.floodDeadlineLocked()
		job.mu.Unlock()
		if err != nil {
			return err
		}
		if time.Now().Before(until) {
			return fmt.Errorf("FLOOD_WAIT active until %s; no Telegram write sent", until.UTC().Format(time.RFC3339))
		}
	}
	return nil
}
func telegramWrite(name string) bool {
	switch name {
	case "send_message", "reply_message", "click_button", "send_file", "edit_message", "delete_messages", "forward_messages", "copy_message", "send_inline_bot_result", "send_reaction", "mark_as_read", "raw_call":
		return true
	}
	return false
}
