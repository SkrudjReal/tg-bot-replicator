package bot

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"
	"strconv"
	"unicode/utf8"
)

type MenuCommand struct {
	Command     string `json:"command"`
	Description string `json:"description"`
}
type Menu struct {
	SourceChat     string        `json:"source_chat"`
	ObserverUserID string        `json:"observer_user_id,omitempty"`
	Commands       []MenuCommand `json:"commands"`
}

// LoadMenu reads a sanitized private source-menu export; it never invents or
// merges command lists from another dialog/account.
func LoadMenu(path string) (Menu, error) {
	f, err := os.Open(path)
	if err != nil {
		return Menu{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return Menu{}, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 1<<20 {
		return Menu{}, errors.New("command menu must be a private regular file, at most 1 MiB")
	}
	var result Menu
	decoder := json.NewDecoder(io.LimitReader(f, 1<<20))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&result); err != nil {
		return Menu{}, err
	}
	var trailing any
	if err = decoder.Decode(&trailing); err != io.EOF {
		return Menu{}, errors.New("trailing data in command menu")
	}
	if !regexp.MustCompile(`^[0-9]{1,20}$`).MatchString(result.SourceChat) || len(result.Commands) > 100 {
		return Menu{}, errors.New("invalid source command menu")
	}
	if result.ObserverUserID != "" {
		if id, e := strconv.ParseInt(result.ObserverUserID, 10, 64); e != nil || id <= 0 {
			return Menu{}, errors.New("invalid observer user ID")
		}
	}
	seen := map[string]bool{}
	for _, c := range result.Commands {
		if !commandName.MatchString(c.Command) || utf8.RuneCountInString(c.Description) < 1 || utf8.RuneCountInString(c.Description) > 256 || seen[c.Command] {
			return Menu{}, errors.New("invalid or duplicate source command")
		}
		seen[c.Command] = true
	}
	return result, nil
}
