package mtproto

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/gotd/td/tg"
	"io"
	"os"
	"regexp"
	"strconv"
	"unicode/utf8"
)

func loadCommandMenu(path string) ([]tg.BotCommand, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Size() > 1<<20 {
		return nil, errors.New("command menu must be a private regular file, at most 1 MiB")
	}
	var source struct {
		SourceChat     string `json:"source_chat"`
		ObserverUserID string `json:"observer_user_id,omitempty"`
		Commands       []struct {
			Command     string `json:"command"`
			Description string `json:"description"`
		} `json:"commands"`
	}
	decoder := json.NewDecoder(io.LimitReader(f, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&source); err != nil {
		return nil, err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, errors.New("trailing data in command menu")
	}
	if !regexp.MustCompile(`^[0-9]{1,20}$`).MatchString(source.SourceChat) || len(source.Commands) > 100 {
		return nil, errors.New("invalid source command menu")
	}
	if source.ObserverUserID!=""{if id,err:=strconv.ParseInt(source.ObserverUserID,10,64);err!=nil||id<=0{return nil,errors.New("invalid observer user ID")}}
	commands := []tg.BotCommand{}
	seen := map[string]bool{}
	for _, c := range source.Commands {
		if !regexp.MustCompile(`^[a-z0-9_]{1,32}$`).MatchString(c.Command) || utf8.RuneCountInString(c.Description) < 1 || utf8.RuneCountInString(c.Description) > 256 || seen[c.Command] {
			return nil, errors.New("invalid or duplicate source command")
		}
		seen[c.Command] = true
		commands = append(commands, tg.BotCommand{Command: c.Command, Description: c.Description})
	}
	return commands, nil
}
func syncCommandMenu(ctx context.Context, api *tg.Client, path string, peerHash ...func(int64) (int64, bool, error)) error {
	commands, err := loadCommandMenu(path)
	if err != nil {
		return err
	}
	scopes := []tg.BotCommandScopeClass{&tg.BotCommandScopeDefault{}, &tg.BotCommandScopeUsers{}}
	if len(peerHash) > 0 {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var metadata struct {
			ObserverUserID string `json:"observer_user_id"`
		}
		if err = json.Unmarshal(data, &metadata); err != nil {
			return err
		}
		if metadata.ObserverUserID != "" {
			id, err := strconv.ParseInt(metadata.ObserverUserID, 10, 64)
			if err != nil || id <= 0 {
				return errors.New("invalid observer user ID")
			}
			hash, found, err := peerHash[0](id)
			if err != nil {
				return err
			}
			if found {
				scopes = append(scopes, &tg.BotCommandScopePeer{Peer: &tg.InputPeerUser{UserID: id, AccessHash: hash}})
			}
		}
	}
	for _, scope := range scopes {
		for _, lang := range []string{"", "ru", "en"} {
			accepted, err := api.BotsSetBotCommands(ctx, &tg.BotsSetBotCommandsRequest{Scope: scope, LangCode: lang, Commands: commands})
			if err != nil {
				return err
			}
			if !accepted {
				return errors.New("Telegram rejected the source command menu")
			}
		}
	}
	return nil
}
