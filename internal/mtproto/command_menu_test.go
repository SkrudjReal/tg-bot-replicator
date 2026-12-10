package mtproto

import (
	"context"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"os"
	"path/filepath"
	"testing"
)

type menuInvoker func(context.Context, bin.Encoder, bin.Decoder) error

func (f menuInvoker) Invoke(ctx context.Context, in bin.Encoder, out bin.Decoder) error {
	return f(ctx, in, out)
}

func TestMenuPublishesDefaultAndPrivateChatScopes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "commands.json")
	if err := os.WriteFile(path, []byte(`{"source_chat":"7","commands":[{"command":"hello","description":"Observed command"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	api := tg.NewClient(menuInvoker(func(_ context.Context, in bin.Encoder, out bin.Decoder) error {
		r, ok := in.(*tg.BotsSetBotCommandsRequest)
		if !ok {
			t.Fatalf("unexpected %T", in)
		}
		if len(r.Commands) != 1 || r.Commands[0].Command != "hello" {
			t.Fatal("menu was hardcoded")
		}
		seen[r.Scope.TypeName()+":"+r.LangCode] = true
		var b bin.Buffer
		b.PutBool(true)
		return out.Decode(&b)
	}))
	if err := syncCommandMenu(context.Background(), api, path); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 6 || !seen["botCommandScopeUsers:ru"] || !seen["botCommandScopeDefault:"] {
		t.Fatal(seen)
	}
}
func TestMenuOverridesOnlyTheObservedPrivatePeer(t *testing.T){
 path:=filepath.Join(t.TempDir(),"commands.json")
 if err:=os.WriteFile(path,[]byte(`{"source_chat":"7","observer_user_id":"42","commands":[{"command":"hello","description":"Observed command"}]}`),0600);err!=nil{t.Fatal(err)}
 peers:=0
 api:=tg.NewClient(menuInvoker(func(_ context.Context,in bin.Encoder,out bin.Decoder)error{
  r:=in.(*tg.BotsSetBotCommandsRequest)
  if scope,ok:=r.Scope.(*tg.BotCommandScopePeer);ok{peer:=scope.Peer.(*tg.InputPeerUser);if peer.UserID!=42||peer.AccessHash!=99{t.Fatal("wrong private scope")};peers++}
  var b bin.Buffer;b.PutBool(true);return out.Decode(&b)
 }))
 if err:=syncCommandMenu(context.Background(),api,path,func(id int64)(int64,bool,error){if id!=42{t.Fatal(id)};return 99,true,nil});err!=nil{t.Fatal(err)}
 if peers!=3{t.Fatal("private peer scope not updated",peers)}
}

func TestObservedMenuValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "commands.json")
	good := `{"source_chat":"7","commands":[{"command":"start","description":"Menu"},{"command":"language","description":"Language"}]}`
	if err := os.WriteFile(path, []byte(good), 0600); err != nil {
		t.Fatal(err)
	}
	commands, err := loadCommandMenu(path)
	if err != nil || len(commands) != 2 || commands[1].Command != "language" {
		t.Fatal(commands, err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadCommandMenu(path); err == nil {
		t.Fatal("public menu file accepted")
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		`{"source_chat":"7","commands":[{"command":"../../mcp","description":"No"}]}`,
		`{"source_chat":"7","commands":[{"command":"start","description":""}]}`,
		`{"source_chat":"7","commands":[{"command":"start","description":"A"},{"command":"start","description":"B"}]}`,
	} {
		if err := os.WriteFile(path, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadCommandMenu(path); err == nil {
			t.Fatal("invalid source command accepted")
		}
	}
}
