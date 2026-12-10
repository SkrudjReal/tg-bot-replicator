package userclient

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

const mediaQueueFile = "media-queue.json"
const mediaManifestFile = "media-manifest.json"
const maxQueuedMedia = 2048

// Locations are private transport data, never sent to Luna or tool responses.
type mediaEntry struct {
	Key        string                        `json:"key"`
	Kind       string                        `json:"kind"`
	ID         string                        `json:"id"`
	DC         int                           `json:"dc"`
	Size       int64                         `json:"size"`
	MessageIDs []int                         `json:"message_ids"`
	Status     string                        `json:"status"`
	Error      string                        `json:"error,omitempty"`
	File       string                        `json:"file,omitempty"`
	SHA256     string                        `json:"sha256,omitempty"`
	Attempts   int                           `json:"attempts"`
	Photo      *tg.InputPhotoFileLocation    `json:"photo,omitempty"`
	Document   *tg.InputDocumentFileLocation `json:"document,omitempty"`
}
type mediaQueue struct {
	Entries   map[string]mediaEntry `json:"entries"`
	NotBefore time.Time             `json:"not_before,omitempty"`
}

func (s *Service) loadMediaLocked() error {
	if s.mediaLoaded {
		return nil
	}
	s.mediaQueue.Entries = map[string]mediaEntry{}
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		return err
	}
	defer root.Close()
	info, err := root.Lstat(mediaQueueFile)
	if errors.Is(err, os.ErrNotExist) {
		s.mediaLoaded = true
		return nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 16<<20 {
		return errors.New("media queue must be a private regular file <= 16 MiB")
	}
	f, err := root.Open(mediaQueueFile)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := json.NewDecoder(io.LimitReader(f, (16<<20)+1)).Decode(&s.mediaQueue); err != nil {
		return fmt.Errorf("invalid media queue: %w", err)
	}
	if s.mediaQueue.Entries == nil || len(s.mediaQueue.Entries) > maxQueuedMedia {
		return errors.New("invalid media queue entries")
	}
	for key, e := range s.mediaQueue.Entries {
		if e.Key != key || key != e.Kind+":"+e.ID || len(e.MessageIDs) == 0 || len(e.MessageIDs) > 64 {
			return errors.New("invalid media queue identity")
		}
		switch e.Status {
		case "pending", "failed", "downloaded":
			if e.DC <= 0 || e.Size <= 0 || e.Size > maxMediaBytes ||
				!((e.Kind == "photo" && e.Photo != nil && e.Document == nil && decimal(e.Photo.ID) == e.ID) ||
					(e.Kind == "document" && e.Document != nil && e.Photo == nil && decimal(e.Document.ID) == e.ID)) {
				return errors.New("invalid media queue location")
			}
		case "skipped":
		default:
			return errors.New("invalid media queue status")
		}
	}
	s.mediaLoaded = true
	return nil
}

func (s *Service) writeMediaJSON(name string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(data) > 16<<20 {
		return errors.New("media registry exceeds 16 MiB")
	}
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		return err
	}
	defer root.Close()
	tmp := ".media-" + rand.Text()
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return root.Rename(tmp, name)
}

func mediaRow(e mediaEntry) Object {
	return Object{"key": e.Key, "kind": e.Kind, "id": e.ID, "bytes": e.Size,
		"message_ids": e.MessageIDs, "status": e.Status, "error": e.Error,
		"file": e.File, "sha256": e.SHA256, "attempts": e.Attempts}
}
func (s *Service) mediaRowsLocked() []Object {
	keys := make([]string, 0, len(s.mediaQueue.Entries))
	for key := range s.mediaQueue.Entries {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	rows := make([]Object, 0, len(keys))
	for _, key := range keys {
		rows = append(rows, mediaRow(s.mediaQueue.Entries[key]))
	}
	return rows
}
func (s *Service) saveMediaLocked() error {
	if err := s.writeMediaJSON(mediaQueueFile, s.mediaQueue); err != nil {
		return err
	}
	return s.writeMediaJSON(mediaManifestFile, Object{"chat": decimal(s.target.ID), "items": s.mediaRowsLocked(), "not_before": s.mediaQueue.NotBefore})
}

// Capture the original location before edits/deletions can replace the message.
// This does disk I/O only; neither Telegram nor an LLM is called here.
func (s *Service) rememberMedia(m *tg.Message) error {
	if s.dir == "" || m.Out {
		return nil
	}
	if _, ok := targetMessage(m, s.target.ID); !ok {
		return nil
	}
	e := mediaEntry{Status: "pending", MessageIDs: []int{m.ID}}
	switch x := m.Media.(type) {
	case *tg.MessageMediaPhoto:
		if p, ok := x.Photo.(*tg.Photo); ok {
			e.Kind, e.ID = "photo", decimal(p.ID)
		}
	case *tg.MessageMediaDocument:
		if d, ok := x.Document.(*tg.Document); ok {
			e.Kind, e.ID = "document", decimal(d.ID)
		}
	}
	if e.ID == "" {
		return nil
	}
	e.Key = e.Kind + ":" + e.ID
	loc, dc, size, err := mediaLocation(m)
	e.DC, e.Size = dc, size
	if err != nil || size <= 0 || size > maxMediaBytes {
		e.Status, e.Error = "skipped", "unsupported, protected, disappearing or oversized media"
	} else {
		switch x := loc.(type) {
		case *tg.InputPhotoFileLocation:
			x.FileReference = bytes.Clone(x.FileReference)
			e.Photo = x
		case *tg.InputDocumentFileLocation:
			x.FileReference = bytes.Clone(x.FileReference)
			e.Document = x
		}
	}
	s.mediaMu.Lock()
	defer s.mediaMu.Unlock()
	if err := s.loadMediaLocked(); err != nil {
		return err
	}
	if old, ok := s.mediaQueue.Entries[e.Key]; ok {
		e.MessageIDs = append([]int{}, old.MessageIDs...)
		found := false
		for _, id := range e.MessageIDs {
			found = found || id == m.ID
		}
		if !found {
			e.MessageIDs = append(e.MessageIDs, m.ID)
			if len(e.MessageIDs) > 64 {
				e.MessageIDs = e.MessageIDs[len(e.MessageIDs)-64:]
			}
		}
		e.Attempts, e.File, e.SHA256 = old.Attempts, old.File, old.SHA256
		if old.Status == "downloaded" || (old.Status == "failed" && bytes.Equal(mediaFileReference(old), mediaFileReference(e))) {
			e.Status, e.Error = old.Status, old.Error
		}
		a, _ := json.Marshal(old)
		b, _ := json.Marshal(e)
		if bytes.Equal(a, b) {
			return nil
		}
	} else if len(s.mediaQueue.Entries) >= maxQueuedMedia {
		return errors.New("media queue reached 2048 entries; archive deliberately before continuing")
	}
	s.mediaQueue.Entries[e.Key] = e
	return s.saveMediaLocked()
}
func mediaFileReference(e mediaEntry) []byte {
	if e.Photo != nil {
		return e.Photo.FileReference
	}
	if e.Document != nil {
		return e.Document.FileReference
	}
	return nil
}

func (s *Service) mediaQueueInfo(skip, limit int) (Object, error) {
	if skip < 0 || limit < 1 || limit > 100 {
		return nil, errors.New("skip must be >= 0; limit must be 1..100")
	}
	s.mediaMu.Lock()
	defer s.mediaMu.Unlock()
	if err := s.loadMediaLocked(); err != nil {
		return nil, err
	}
	rows := s.mediaRowsLocked()
	counts := map[string]int{}
	for _, row := range rows {
		counts[row["status"].(string)]++
	}
	start := min(skip, len(rows))
	end := min(start+limit, len(rows))
	return Object{"chat": decimal(s.target.ID), "total": len(rows), "counts": counts,
		"items": rows[start:end], "has_more": end < len(rows),
		"manifest_file": filepath.Join(s.dir, mediaManifestFile), "not_before": s.mediaQueue.NotBefore}, nil
}
func (s *Service) mediaDeadline() (time.Time, error) {
	if s.dir == "" {
		return time.Time{}, nil
	}
	s.mediaMu.Lock()
	defer s.mediaMu.Unlock()
	if err := s.loadMediaLocked(); err != nil {
		return time.Time{}, err
	}
	return s.mediaQueue.NotBefore, nil
}

func (s *Service) validMediaFile(e mediaEntry) bool {
	if !strings.HasPrefix(e.File, "media/") || filepath.Clean(e.File) != e.File || e.SHA256 == "" {
		return false
	}
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		return false
	}
	defer root.Close()
	info, err := root.Lstat(e.File)
	if err != nil || !info.Mode().IsRegular() || info.Size() != e.Size || info.Mode().Perm()&0077 != 0 {
		return false
	}
	f, err := root.Open(e.File)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, io.LimitReader(f, maxMediaBytes+1))
	return err == nil && hex.EncodeToString(h.Sum(nil)) == e.SHA256
}
func (s *Service) downloadMediaEntry(ctx context.Context, e mediaEntry) (Object, error) {
	var loc tg.InputFileLocationClass
	if e.Photo != nil {
		loc = e.Photo
	} else if e.Document != nil {
		loc = e.Document
	} else {
		return nil, errors.New("missing captured media location")
	}
	return s.downloadLocation(ctx, loc, e.DC, e.Size, e.MessageIDs[len(e.MessageIDs)-1])
}

func (s *Service) downloadQueuedMedia(ctx context.Context, limit int, retry bool, download func(context.Context, mediaEntry) (Object, error)) (Object, error) {
	if limit < 1 || limit > 100 {
		return nil, errors.New("limit must be 1..100")
	}
	s.jobMu.Lock()
	job := s.job
	s.jobMu.Unlock()
	if job != nil && job.Snapshot().Status == "running" {
		return nil, errors.New("download queued media after traversal pauses or finishes; do not lower decision budgets for media")
	}
	if !s.mediaBatchMu.TryLock() {
		return nil, errors.New("media batch already running for this chat")
	}
	defer s.mediaBatchMu.Unlock()
	if err := s.checkFloodWait(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	s.mediaMu.Lock()
	if err := s.loadMediaLocked(); err != nil {
		s.mediaMu.Unlock()
		return nil, err
	}
	keys := make([]string, 0, len(s.mediaQueue.Entries))
	for key := range s.mediaQueue.Entries {
		keys = append(keys, key)
	}
	s.mediaMu.Unlock()
	sort.Strings(keys)
	results := []Object{}
	var bytesAttempted int64
	stop := ""
	for _, key := range keys {
		if ctx.Err() != nil {
			stop = ctx.Err().Error()
			break
		}
		if len(results) >= limit {
			break
		}
		s.mediaMu.Lock()
		e := s.mediaQueue.Entries[key]
		s.mediaMu.Unlock()
		if e.Status == "skipped" || (e.Status == "failed" && !retry) || (e.Status == "downloaded" && s.validMediaFile(e)) {
			continue
		}
		if bytesAttempted+e.Size > 128<<20 {
			stop = "batch byte budget reached"
			break
		}
		bytesAttempted += e.Size
		out, err := download(ctx, e)
		s.mediaMu.Lock()
		current := s.mediaQueue.Entries[key] // Keep newer references observed during I/O.
		current.Attempts++
		if err == nil {
			path, _ := out["path"].(string)
			file, relErr := filepath.Rel(s.dir, path)
			current.File, current.SHA256 = file, fmt.Sprint(out["sha256"])
			if relErr != nil || !s.validMediaFile(current) {
				err = errors.New("downloaded media failed local integrity check")
			} else {
				current.Status, current.Error = "downloaded", ""
			}
		}
		if err != nil {
			current.Status, current.Error = "failed", "media download failed"
			if rpc, ok := tgerr.As(err); ok {
				current.Error = fmt.Sprintf("Telegram %s (%d)", rpc.Type, rpc.Code)
				if rpc.Type == "FLOOD_WAIT" {
					s.mediaQueue.NotBefore = time.Now().UTC().Add(time.Duration(max(1, rpc.Argument)) * time.Second)
					stop = current.Error
				}
			}
			if ctx.Err() != nil {
				current.Status, stop = "pending", ctx.Err().Error()
			} else if !bytes.Equal(mediaFileReference(current), mediaFileReference(e)) {
				current.Status = "pending" // A refreshed reference was not attempted yet.
			}
		}
		s.mediaQueue.Entries[key] = current
		saveErr := s.saveMediaLocked()
		s.mediaMu.Unlock()
		if saveErr != nil {
			return nil, saveErr
		}
		results = append(results, mediaRow(current))
		if stop != "" {
			break
		}
	}
	info, err := s.mediaQueueInfo(0, 1)
	if err != nil {
		return nil, err
	}
	delete(info, "items")
	delete(info, "has_more")
	info["processed"], info["results"], info["stopped_reason"] = len(results), results, stop
	return info, nil
}
