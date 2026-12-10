package userclient

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/gotd/td/telegram/downloader"
	"github.com/gotd/td/tg"
)

const maxMediaBytes = 16 << 20

type limitedWriter struct {
	w         io.Writer
	remaining int64
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	if int64(len(p)) > w.remaining {
		return 0, errors.New("download exceeds size limit")
	}
	n, err := w.w.Write(p)
	w.remaining -= int64(n)
	return n, err
}
func mediaLocation(m *tg.Message) (loc tg.InputFileLocationClass, dc int, size int64, err error) {
	if m.Noforwards {
		return nil, 0, 0, errors.New("protected media")
	}
	switch media := m.Media.(type) {
	case *tg.MessageMediaDocument:
		if d, ok := media.Document.(*tg.Document); ok && media.TTLSeconds == 0 {
			return d.AsInputDocumentFileLocation(""), d.DCID, d.Size, nil
		}
	case *tg.MessageMediaPhoto:
		if p, ok := media.Photo.(*tg.Photo); ok && media.TTLSeconds == 0 {
			var best int
			var typ string
			for _, choice := range p.Sizes {
				var n int
				var t string
				switch x := choice.(type) {
				case *tg.PhotoSize:
					n = x.Size
					t = x.Type
				case *tg.PhotoSizeProgressive:
					for _, s := range x.Sizes {
						n = max(n, s)
					}
					t = x.Type
				}
				if n > best && n <= maxMediaBytes {
					best = n
					typ = t
				}
			}
			if typ != "" {
				return p.AsInputPhotoFileLocation(typ), p.DCID, int64(best), nil
			}
		}
	}
	return nil, 0, 0, errors.New("no downloadable regular document or photo")
}
func (s *Service) download(ctx context.Context, m *tg.Message) (any, error) {
	loc, dc, size, err := mediaLocation(m)
	if err != nil {
		return nil, err
	}
	return s.downloadLocation(ctx, loc, dc, size, m.ID)
}
func (s *Service) downloadLocation(ctx context.Context, loc tg.InputFileLocationClass, dc int, size int64, messageID int) (Object, error) {
	if size <= 0 || size > maxMediaBytes {
		return nil, errors.New("media size outside 1 byte to 16 MiB")
	}
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err = root.Mkdir("media", 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	info, err := root.Lstat("media")
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("media directory must be private and local")
	}
	filename := filepath.Join("media", rand.Text()+".bin")
	f, err := root.OpenFile(filename, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		f.Close()
		if !ok {
			_ = root.Remove(filename)
		}
	}()
	pool, err := s.client.DC(ctx, dc, 1)
	if err != nil {
		return nil, err
	}
	defer pool.Close()
	hash := sha256.New()
	writer := &limitedWriter{io.MultiWriter(f, hash), size}
	_, err = downloader.NewDownloader().Download(tg.NewClient(pool), loc).Stream(ctx, writer)
	if err != nil {
		return nil, err
	}
	if writer.remaining != 0 {
		return nil, errors.New("incomplete media download")
	}
	if err = f.Close(); err != nil {
		return nil, err
	}
	ok = true
	return Object{"path": filepath.Join(s.dir, filename), "bytes": size, "message_id": messageID, "sha256": hex.EncodeToString(hash.Sum(nil))}, nil
}
