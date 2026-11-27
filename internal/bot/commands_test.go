package bot

import (
	"context"
	"testing"
)

func TestDispatch(t *testing.T) {
	c := Commands{}
	c.Handle("start", func(_ context.Context, m Message) (Reply, error) { return Reply{Text: m.Argument}, nil })
	reply, ok, err := c.Dispatch(context.Background(), "TestBot", "/start@TESTbot  one two ", Message{})
	if !ok || err != nil || reply.Text != "one two" {
		t.Fatalf("unexpected dispatch: %#v, %v, %v", reply, ok, err)
	}
	for _, text := range []string{"hello", "/start@", "/start@anotherbot", "/unknown", " /start"} {
		if _, ok, _ := c.Dispatch(context.Background(), "TestBot", text, Message{}); ok {
			t.Fatalf("unexpected command %q", text)
		}
	}
	defer func() {
		if recover() == nil {
			t.Fatal("duplicate command accepted")
		}
	}()
	c.Handle("start", c["start"])
}
