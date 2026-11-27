package userclient

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"
)

func staged(dir, name string) (*os.File, int64, error) {
	if !filepath.IsLocal(name) || filepath.Base(name) != name || strings.HasPrefix(name, ".") || strings.ContainsAny(name, "\\\r\n\x00") {
		return nil, 0, errors.New("use a plain filename in the private uploads directory")
	}
	folder := filepath.Join(dir, "uploads")
	stat, err := os.Lstat(folder)
	if err != nil || !stat.IsDir() || stat.Mode().Perm()&0077 != 0 {
		return nil, 0, errors.New("create uploads with mode 0700 under MCP_STATE_DIR and stage a file")
	}
	root, err := os.OpenRoot(folder)
	if err != nil {
		return nil, 0, err
	}
	defer root.Close()
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, 0, errors.New("cannot open staged file")
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxMediaBytes {
		f.Close()
		return nil, 0, errors.New("stage a regular file between 1 byte and 16 MiB")
	}
	return f, info.Size(), nil
}
func (s *Service) sendFile(ctx context.Context, name, caption string, photo bool) (any, error) {
	f, size, err := staged(s.dir, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var sample [512]byte
	n, err := f.ReadAt(sample[:], 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	mime := http.DetectContentType(sample[:n])
	if photo && mime != "image/jpeg" && mime != "image/png" {
		return nil, errors.New("as_photo requires a JPEG or PNG")
	}
	file, err := uploader.NewUploader(s.api).Upload(ctx, uploader.NewUpload(name, io.LimitReader(f, size), size))
	if err != nil {
		return nil, err
	}
	var media tg.InputMediaClass = &tg.InputMediaUploadedDocument{File: file, MimeType: mime, ForceFile: true, Attributes: []tg.DocumentAttributeClass{&tg.DocumentAttributeFilename{FileName: name}}}
	if photo {
		media = &tg.InputMediaUploadedPhoto{File: file}
	}
	return sent(s.api.MessagesSendMedia(ctx, &tg.MessagesSendMediaRequest{Peer: s.peer(), Media: media, Message: caption, RandomID: randomID()}))
}
