package userclient

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf16"
)

// Map only the bot's own deep links. Third-party URLs and all other content stay exact.
func replicaMessages(messages []Message, source, target string) []Message {
	if source == "" || target == "" || source == target {
		return messages
	}
	data, _ := json.Marshal(messages)
	var out []Message
	_ = json.Unmarshal(data, &out)
	old, new := "https://t.me/"+source, "https://t.me/"+target
	for i := range out {
		m := &out[i]
		pos := 0
		for {
			n := strings.Index(m.Text[pos:], old)
			if n < 0 {
				break
			}
			n += pos
			end := n + len(old)
			if end < len(m.Text) && m.Text[end] != '?' && m.Text[end] != '/' && m.Text[end] != ' ' && m.Text[end] != '\n' {
				pos = end
				continue
			}
			start16 := len(utf16.Encode([]rune(m.Text[:n])))
			end16 := start16 + len(old)
			delta := len(new) - len(old)
			for _, e := range m.Entities {
				offset := int(e["offset"].(float64))
				length := int(e["length"].(float64))
				if offset >= end16 {
					e["offset"] = offset + delta
				} else if offset <= start16 && offset+length >= end16 {
					e["length"] = length + delta
				}
			}
			m.Text = m.Text[:n] + new + m.Text[end:]
			pos = n + len(new)
		}
	}
	return out
}

func (s *Service) explorationSource(chat string) (*Service, error) {
	root := s.sourceRoot
	if root == nil {
		root = s
	}
	if chat == "" || chat == decimal(root.target.ID) {
		return root, nil
	}
	root.watchMu.Lock()
	selected := root.watches[chat]
	root.watchMu.Unlock()
	if selected == nil {
		return nil, errors.New("source_chat must be a watched bot")
	}
	return selected, nil
}
