package userclient

import (
	"encoding/json"
	"github.com/gotd/td/tg"
	"os"
	"path/filepath"
)

// Export observed metadata for an explicitly configured replica runtime.
func (s *Service) exportCommandMenu(commands []tg.BotCommand) (string, error) {
	if s.dir == "" {
		return "", nil
	}
	root := s
	if s.sourceRoot != nil {
		root = s.sourceRoot
	}
	dir := filepath.Join(root.dir, "chats", decimal(s.target.ID))
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	rows := []Object{}
	for _, c := range commands {
		rows = append(rows, Object{"command": c.Command, "description": c.Description})
	}
	data := Object{"source_chat": decimal(s.target.ID), "commands": rows}
	if s.self != nil {
		data["observer_user_id"] = decimal(s.self.ID)
	}
	file, err := os.CreateTemp(dir, ".commands-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(file.Name())
	if err = json.NewEncoder(file).Encode(data); err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "commands.json")
	return path, os.Rename(file.Name(), path)
}
