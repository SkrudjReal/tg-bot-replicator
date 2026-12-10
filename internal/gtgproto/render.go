package gtgproto

import (
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/i-execute/GTG/client"
	"github.com/i-execute/GTG/tlpack"
	"tg-bot-replicator/internal/bot"
)

type renderer struct {
	api    caller
	digest [32]byte
	photo  tlpack.Value
}

func rpcIs(err error, names ...string) bool {
	var rpc *client.RPCError
	if !errors.As(err, &rpc) {
		return false
	}
	for _, name := range names {
		if rpc.Message == name {
			return true
		}
	}
	return false
}

func (r *renderer) media(ctx context.Context, data []byte, id int64) (tlpack.Value, error) {
	if len(data) > 10<<20 {
		return tlpack.Value{}, errors.New("reply photo exceeds 10 MiB")
	}
	digest := sha256.Sum256(data)
	if r.photo.Kind() != tlpack.KindInvalid && digest == r.digest {
		return r.photo, nil
	}
	const partSize = 512 << 10
	parts := (len(data) + partSize - 1) / partSize
	for part := 0; part < parts; part++ {
		end := min((part+1)*partSize, len(data))
		result, err := r.api.InvokeObject(ctx, "upload.saveFilePart", map[string]tlpack.Value{"file_id": tlpack.VInt64(id), "file_part": tlpack.VInt32(int32(part)), "bytes": tlpack.VBytes(data[part*partSize : end])})
		if err != nil {
			return tlpack.Value{}, err
		}
		if result.Object() == nil || result.Object().Plan().Name != "boolTrue" {
			return tlpack.Value{}, errors.New("photo part rejected")
		}
	}
	checksum := md5.Sum(data) // Telegram inputFile protocol checksum, not a security primitive.
	file, err := object(r.api, "inputFile", map[string]tlpack.Value{"id": tlpack.VInt64(id), "parts": tlpack.VInt32(int32(parts)), "name": tlpack.VString("image.jpg"), "md5_checksum": tlpack.VString(hex.EncodeToString(checksum[:]))})
	if err != nil {
		return tlpack.Value{}, err
	}
	return object(r.api, "inputMediaUploadedPhoto", map[string]tlpack.Value{"file": file})
}

func (r *renderer) remember(result *client.ObjectResult, data []byte) {
	if len(data) == 0 || result == nil || result.Object() == nil {
		return
	}
	for _, v := range list(result.Object(), "updates") {
		update, _ := v.Object()
		photo := nested(nested(nested(update, "message"), "media"), "photo")
		if photo == nil || photo.Plan().Name != "photo" {
			continue
		}
		id, err := object(r.api, "inputPhoto", map[string]tlpack.Value{"id": field(photo, "id"), "access_hash": field(photo, "access_hash"), "file_reference": field(photo, "file_reference")})
		if err != nil {
			continue
		}
		media, err := object(r.api, "inputMediaPhoto", map[string]tlpack.Value{"id": id})
		if err == nil {
			r.photo = media
			r.digest = sha256.Sum256(data)
		}
	}
}

func (r *renderer) send(ctx context.Context, botID, userID, hash, eventID int64, editID int32, reply bot.Reply) error {
	if reply.NoUpdate {
		return nil
	}
	peer, err := object(r.api, "inputPeerUser", map[string]tlpack.Value{"user_id": tlpack.VInt64(userID), "access_hash": tlpack.VInt64(hash)})
	if err != nil {
		return err
	}
	style, haveKeyboard, err := keyboard(r.api, reply)
	if err != nil {
		return err
	}
	formatted, err := entities(r.api, reply)
	if err != nil {
		return err
	}
	fields := map[string]tlpack.Value{"peer": peer, "message": tlpack.VString(reply.Text), "entities": formatted}
	if haveKeyboard {
		fields["reply_markup"] = style
	}
	method := "messages.sendMessage"
	if reply.Edit && editID != 0 {
		method = "messages.editMessage"
		fields["id"] = tlpack.VInt32(editID)
	} else {
		fields["random_id"] = tlpack.VInt64(randomID(botID, userID, eventID))
	}
	if len(reply.Photo) > 0 {
		media, err := r.media(ctx, reply.Photo, randomID(botID, userID, eventID)^0x5a5a5a5a)
		if err != nil {
			return err
		}
		fields["media"] = media
		if method != "messages.editMessage" {
			method = "messages.sendMedia"
		}
	}
	result, err := r.api.InvokeObject(ctx, method, fields)
	if rpcIs(err, "FILE_REFERENCE_EXPIRED") && len(reply.Photo) > 0 && r.photo.Kind() != tlpack.KindInvalid {
		r.photo = tlpack.Value{}
		return r.send(ctx, botID, userID, hash, eventID, editID, reply)
	}
	if rpcIs(err, "MESSAGE_NOT_MODIFIED", "USER_IS_BLOCKED", "INPUT_USER_DEACTIVATED", "CHAT_WRITE_FORBIDDEN", "RANDOM_ID_DUPLICATE") {
		return nil
	}
	if err != nil {
		return err
	}
	r.remember(result, reply.Photo)
	if editID != 0 && !reply.Edit {
		_, err = r.api.InvokeObject(ctx, "messages.deleteMessages", map[string]tlpack.Value{"revoke": tlpack.VTrue(), "id": tlpack.VList([]tlpack.Value{tlpack.VInt32(editID)})})
		if err != nil && !rpcIs(err, "MESSAGE_ID_INVALID") {
			return fmt.Errorf("delete previous reply: %w", err)
		}
	}
	return nil
}
