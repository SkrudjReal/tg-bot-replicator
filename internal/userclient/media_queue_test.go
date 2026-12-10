package userclient

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

func mediaTestService(t *testing.T) *Service {
	t.Helper()
	s := &Service{target: &tg.User{ID: 7}, dir: t.TempDir(), events: NewJournal()}
	s.api = tg.NewClient(invoke(func(context.Context, bin.Encoder, bin.Decoder) error {
		t.Fatal("capture or queued download queried Telegram messages")
		return nil
	}))
	return s
}
func mediaTestPhoto(id int64, ref string) *tg.Message {
	return &tg.Message{ID: 1, PeerID: &tg.PeerUser{UserID: 7}, Media: &tg.MessageMediaPhoto{Photo: &tg.Photo{
		ID: id, AccessHash: 987654321, FileReference: []byte(ref), DCID: 2,
		Sizes: []tg.PhotoSizeClass{&tg.PhotoSize{Type: "x", W: 2, H: 2, Size: 4}},
	}}}
}
func mediaTestDownload(t *testing.T, s *Service) func(context.Context, mediaEntry) (Object, error) {
	t.Helper()
	return func(_ context.Context, e mediaEntry) (Object, error) {
		if err := os.MkdirAll(filepath.Join(s.dir, "media"), 0700); err != nil {
			t.Fatal(err)
		}
		data := []byte("jpeg")
		path := filepath.Join(s.dir, "media", e.ID+".bin")
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		h := sha256.Sum256(data)
		return Object{"path": path, "bytes": int64(len(data)), "sha256": hex.EncodeToString(h[:])}, nil
	}
}

func TestMediaQueueSurvivesEditsDeletionRestartAndDeduplicates(t *testing.T) {
	s := mediaTestService(t)
	const bigID int64 = 9223372036854775806
	a := mediaTestPhoto(bigID, "original-reference")
	s.observe(&tg.UpdateShort{Update: &tg.UpdateNewMessage{Message: a}})
	// Captured transport data must not share mutable backing storage with updates.
	a.Media.(*tg.MessageMediaPhoto).Photo.(*tg.Photo).FileReference[0] = 'X'
	b := mediaTestPhoto(2, "second-reference")
	s.observe(&tg.UpdateShort{Update: &tg.UpdateEditMessage{Message: b}})
	b.ID = 2
	s.observe(&tg.UpdateShort{Update: &tg.UpdateNewMessage{Message: b}})
	s.observe(&tg.UpdateShort{Update: &tg.UpdateDeleteMessages{Messages: []int{1, 2}}})
	foreign := mediaTestPhoto(3, "foreign")
	foreign.PeerID = &tg.PeerUser{UserID: 8}
	s.observe(&tg.UpdateShort{Update: &tg.UpdateNewMessage{Message: foreign}})
	foreign.PeerID, foreign.Out = &tg.PeerUser{UserID: 7}, true
	s.observe(&tg.UpdateShort{Update: &tg.UpdateNewMessage{Message: foreign}})

	restored := mediaTestService(t)
	restored.dir = s.dir
	info, err := restored.mediaQueueInfo(0, 100)
	if err != nil || info["total"] != 2 {
		t.Fatal(info, err)
	}
	if got := string(restored.mediaQueue.Entries["photo:9223372036854775806"].Photo.FileReference); got != "original-reference" {
		t.Fatal("original reference lost", got)
	}
	calls := 0
	download := func(ctx context.Context, e mediaEntry) (Object, error) {
		calls++
		return mediaTestDownload(t, restored)(ctx, e)
	}
	result, err := restored.downloadQueuedMedia(context.Background(), 100, false, download)
	if err != nil || result["processed"] != 2 || calls != 2 {
		t.Fatal(result, err, calls)
	}
	result, err = restored.downloadQueuedMedia(context.Background(), 100, false, download)
	if err != nil || result["processed"] != 0 || calls != 2 {
		t.Fatal("already downloaded media fetched twice", result, err, calls)
	}
	// Corrupted local files are repaired rather than falsely reported as cached.
	if err := os.WriteFile(filepath.Join(s.dir, "media", "2.bin"), []byte("bad!"), 0600); err != nil {
		t.Fatal(err)
	}
	result, err = restored.downloadQueuedMedia(context.Background(), 1, false, download)
	if err != nil || result["processed"] != 1 || calls != 3 {
		t.Fatal(result, err, calls)
	}
	manifest, err := os.ReadFile(filepath.Join(s.dir, mediaManifestFile))
	if err != nil || !json.Valid(manifest) || strings.Contains(string(manifest), "reference") || strings.Contains(string(manifest), "987654321") {
		t.Fatal("manifest leaked private transport data", err)
	}
	for _, name := range []string{mediaQueueFile, mediaManifestFile} {
		info, err := os.Stat(filepath.Join(s.dir, name))
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatal("registry is not private", name, err)
		}
	}
}

func TestMediaQueueFailureNeedsExplicitRetryOrFreshReference(t *testing.T) {
	s := mediaTestService(t)
	if err := s.rememberMedia(mediaTestPhoto(1, "old")); err != nil {
		t.Fatal(err)
	}
	calls := 0
	fail := func(context.Context, mediaEntry) (Object, error) {
		calls++
		return nil, &tgerr.Error{Code: 400, Type: "FILE_REFERENCE_EXPIRED"}
	}
	result, err := s.downloadQueuedMedia(context.Background(), 10, false, fail)
	if err != nil || result["processed"] != 1 {
		t.Fatal(result, err)
	}
	result, err = s.downloadQueuedMedia(context.Background(), 10, false, fail)
	if err != nil || result["processed"] != 0 || calls != 1 {
		t.Fatal("failed file retried implicitly", result, err, calls)
	}
	result, err = s.downloadQueuedMedia(context.Background(), 10, true, fail)
	if err != nil || result["processed"] != 1 || calls != 2 {
		t.Fatal("explicit retry was not honored", result, err, calls)
	}
	if err := s.rememberMedia(mediaTestPhoto(1, "fresh")); err != nil {
		t.Fatal(err)
	}
	result, err = s.downloadQueuedMedia(context.Background(), 10, false, mediaTestDownload(t, s))
	if err != nil || result["processed"] != 1 || s.mediaQueue.Entries["photo:1"].Status != "downloaded" {
		t.Fatal("fresh reference not usable", result, err)
	}
}

func TestMediaQueueDocumentsAndPhotosWithSameIDRemainDistinct(t *testing.T) {
	s := mediaTestService(t)
	if err := s.rememberMedia(mediaTestPhoto(1, "photo")); err != nil {
		t.Fatal(err)
	}
	doc := &tg.Message{ID: 2, PeerID: &tg.PeerUser{UserID: 7}, Media: &tg.MessageMediaDocument{Document: &tg.Document{
		ID: 1, AccessHash: 123, FileReference: []byte("document"), DCID: 2, Size: 4,
	}}}
	if err := s.rememberMedia(doc); err != nil {
		t.Fatal(err)
	}
	e := s.mediaQueue.Entries["document:1"]
	if len(s.mediaQueue.Entries) != 2 || e.Document == nil || e.Document.AccessHash != 123 || string(e.Document.FileReference) != "document" {
		t.Fatal("document reference was lost or collided with photo")
	}
	result, err := s.downloadQueuedMedia(context.Background(), 1, false, mediaTestDownload(t, s))
	if err != nil || result["processed"] != 1 || result["counts"].(map[string]int)["pending"] != 1 {
		t.Fatal("batch limit ignored", result, err)
	}
}

func TestMediaQueueKeepsReferenceRefreshedDuringDownload(t *testing.T) {
	s := mediaTestService(t)
	if err := s.rememberMedia(mediaTestPhoto(1, "old")); err != nil {
		t.Fatal(err)
	}
	result, err := s.downloadQueuedMedia(context.Background(), 10, false, func(context.Context, mediaEntry) (Object, error) {
		if err := s.rememberMedia(mediaTestPhoto(1, "new")); err != nil {
			t.Fatal(err)
		}
		return nil, &tgerr.Error{Code: 400, Type: "FILE_REFERENCE_EXPIRED"}
	})
	e := s.mediaQueue.Entries["photo:1"]
	if err != nil || e.Status != "pending" || string(e.Photo.FileReference) != "new" {
		t.Fatal(result, err, e.Status)
	}
}

func TestMediaQueueRejectsProtectedTTLAndOversizedMedia(t *testing.T) {
	s := mediaTestService(t)
	protected := mediaTestPhoto(1, "protected")
	protected.Noforwards = true
	ttl := mediaTestPhoto(2, "ttl")
	ttl.Media.(*tg.MessageMediaPhoto).TTLSeconds = 1
	oversize := &tg.Message{ID: 3, PeerID: &tg.PeerUser{UserID: 7}, Media: &tg.MessageMediaDocument{Document: &tg.Document{ID: 3, Size: maxMediaBytes + 1}}}
	for _, m := range []*tg.Message{protected, ttl, oversize} {
		if err := s.rememberMedia(m); err != nil {
			t.Fatal(err)
		}
	}
	result, err := s.downloadQueuedMedia(context.Background(), 100, false, func(context.Context, mediaEntry) (Object, error) {
		t.Fatal("restricted media was downloaded")
		return nil, nil
	})
	if err != nil || result["processed"] != 0 || len(s.mediaQueue.Entries) != 3 {
		t.Fatal(result, err)
	}
}

func TestMediaQueueFloodWaitPersistsAndBlocksOtherWatches(t *testing.T) {
	s := mediaTestService(t)
	if err := s.rememberMedia(mediaTestPhoto(1, "ref")); err != nil {
		t.Fatal(err)
	}
	result, err := s.downloadQueuedMedia(context.Background(), 100, false, func(context.Context, mediaEntry) (Object, error) {
		return nil, &tgerr.Error{Code: 420, Type: "FLOOD_WAIT", Argument: 60}
	})
	if err != nil || result["stopped_reason"] == "" {
		t.Fatal(result, err)
	}
	restored := mediaTestService(t)
	restored.dir = s.dir
	other := &Service{sourceRoot: restored}
	if err := other.checkFloodWait(); err == nil {
		t.Fatal("persisted media FloodWait ignored")
	}
}

func TestMediaQueueCaptureFailureIsVisibleAndBatchDoesNotInterruptTraversal(t *testing.T) {
	s := mediaTestService(t)
	if err := os.WriteFile(filepath.Join(s.dir, mediaQueueFile), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	s.observe(&tg.UpdateShort{Update: &tg.UpdateNewMessage{Message: mediaTestPhoto(1, "ref")}})
	if _, err := s.events.snapshot(); err == nil {
		t.Fatal("capture failure silently ignored")
	}
	s = mediaTestService(t)
	s.job = &Exploration{state: ExploreState{Status: "running"}}
	_, err := s.downloadQueuedMedia(context.Background(), 10, false, func(context.Context, mediaEntry) (Object, error) {
		t.Fatal("download started during traversal")
		return nil, nil
	})
	if err == nil || s.job.Snapshot().Status != "running" {
		t.Fatal("batch must not stop or interfere with traversal", err)
	}
	// Cancellation leaves media eligible for a later batch.
	s.job = nil
	if err := s.rememberMedia(mediaTestPhoto(1, "ref")); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err := s.downloadQueuedMedia(ctx, 10, false, mediaTestDownload(t, s))
	if err != nil || result["processed"] != 0 || s.mediaQueue.Entries["photo:1"].Status != "pending" {
		t.Fatal(result, err)
	}
	until, err := s.mediaDeadline()
	if err != nil || until.After(time.Now()) {
		t.Fatal(until, err)
	}
}
