package tljson

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
)

func raw(s string) json.RawMessage { return json.RawMessage(s) }
func params(s string) map[string]json.RawMessage {
	var out map[string]json.RawMessage
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		panic(err)
	}
	return out
}

type invoke func(context.Context, bin.Encoder, bin.Decoder) error

func (f invoke) Invoke(ctx context.Context, in bin.Encoder, out bin.Decoder) error {
	return f(ctx, in, out)
}

func TestFlagsPrecisionAndNestedObjects(t *testing.T) {
	p := params(`{"peer":{"_":"inputPeerUser","user_id":"9223372036854775807","access_hash":"-9223372036854775808"},"message":"hi","random_id":"9007199254740993","schedule_date":0,"entities":[],"reply_to":{"_":"inputReplyToMessage","reply_to_msg_id":42}}`)
	obj, _, err := Request("messages.sendMessage", p, nil)
	if err != nil {
		t.Fatal(err)
	}
	req := obj.(*tg.MessagesSendMessageRequest)
	if req.RandomID != 9007199254740993 || req.Peer.(*tg.InputPeerUser).AccessHash != -9223372036854775808 || !req.Flags.Has(10) || !req.Flags.Has(3) || !req.Flags.Has(0) {
		t.Fatal("lost precision or optional presence")
	}
	b := &bin.Buffer{}
	if err := req.Encode(b); err != nil {
		t.Fatal(err)
	}
	var decoded tg.MessagesSendMessageRequest
	if err := decoded.Decode(b); err != nil {
		t.Fatal(err)
	}
	if !decoded.Flags.Has(10) || !decoded.Flags.Has(3) || decoded.RandomID != req.RandomID {
		t.Fatal("flags/long lost on wire")
	}
	for _, bad := range []string{`9007199254740993`, `"9223372036854775808"`, `"1.2"`} {
		p["random_id"] = raw(bad)
		if _, _, err := Request("messages.sendMessage", p, nil); err == nil {
			t.Fatal("accepted invalid long", bad)
		}
	}
}
func TestSharedFlagsAndZeroValues(t *testing.T) {
	d, _ := Lookup("inputMediaUploadedPhoto")
	p := params(`{"file":{"_":"inputFile","id":"1","parts":1,"name":"x","md5_checksum":""},"live_photo":true}`)
	if _, err := object(d, p, nil, 0); err == nil {
		t.Fatal("shared flag accepted missing video")
	}
	p["video"] = raw(`{"_":"inputDocumentEmpty"}`)
	if _, err := object(d, p, nil, 0); err != nil {
		t.Fatal(err)
	}
	p["live_photo"] = raw(`false`)
	if _, err := object(d, p, nil, 0); err == nil {
		t.Fatal("conflicting shared bool")
	}
}
func TestInvalidInputBeforeRPC(t *testing.T) {
	for _, tc := range []struct{ name, input string }{
		{"inputPeerSelf", `{}`}, {"missing.method", `{}`},
		{"users.getUsers", `{"id":[{"_":"inputPeerSelf"}]}`},
		{"users.getUsers", `{"id":[{"_":"inputUserSelf","extra":1}]}`},
		{"users.getUsers", `{"id":[{"_":"inputUserSelf","_":"inputUserEmpty"}]}`},
		{"users.getUsers", `{"id":null}`},
		{"messages.receivedQueue", `{"max_qts":null}`},
		{"messages.receivedQueue", `{"max_qts":"0"}`},
		{"messages.sendMessage", `{"flags":1}`},
		{"messages.getHistory", `{"peer":{"_":"inputPeerSelf"},"offset_id":2147483648}`},
	} {
		t.Run(tc.name+tc.input, func(t *testing.T) {
			called := false
			_, err := Invoke(context.Background(), invoke(func(context.Context, bin.Encoder, bin.Decoder) error { called = true; return nil }), tc.name, params(tc.input), nil)
			if err == nil || called {
				t.Fatal("invalid request reached network", err)
			}
		})
	}
}
func TestResponses(t *testing.T) {
	for _, tc := range []struct {
		typ  string
		wire func(*bin.Buffer)
		want any
	}{
		{"Bool", func(b *bin.Buffer) { b.PutBool(false) }, false},
		{"Vector<long>", func(b *bin.Buffer) { b.PutVectorHeader(2); b.PutLong(9007199254740993); b.PutLong(-1) }, []any{"9007199254740993", "-1"}},
		{"Vector<int>", func(b *bin.Buffer) { b.PutVectorHeader(2); b.PutInt(1); b.PutInt(2) }, []any{1, 2}},
		{"Vector<User>", func(b *bin.Buffer) { b.PutVectorHeader(1); _ = (&tg.UserEmpty{ID: 9007199254740993}).Encode(b) }, []any{map[string]any{"_": "userEmpty", "id": "9007199254740993"}}},
	} {
		t.Run(tc.typ, func(t *testing.T) {
			b := &bin.Buffer{}
			tc.wire(b)
			r := &Response{Type: tc.typ}
			if err := r.Decode(b); err != nil {
				t.Fatal(err)
			}
			v, err := Value(reflect.ValueOf(r.Value), 0)
			if err != nil || !reflect.DeepEqual(v, tc.want) {
				t.Fatalf("%#v != %#v (%v)", v, tc.want, err)
			}
		})
	}
}
func TestGenericWrapper(t *testing.T) {
	obj, result, err := Request("invokeWithoutUpdates", params(`{"query":{"_":"users.getUsers","id":[{"_":"inputUserSelf"}]}}`), nil)
	if err != nil || result != "Vector<User>" {
		t.Fatal(result, err)
	}
	if _, ok := obj.(*tg.InvokeWithoutUpdatesRequest).Query.(*tg.UsersGetUsersRequest); !ok {
		t.Fatal("generic query not typed")
	}
}

// Exercise every method and every generated constructor against its binary codec.
// Child constructors use a minimal required-only payload to avoid recursive expansion.
func TestEntireSchema(t *testing.T) {
	names := []string{}
	for name := range catalog().defs {
		names = append(names, name)
	}
	sort.Strings(names)
	methods, constructors := 0, 0
	for _, name := range names {
		d := catalog().defs[name]
		if _, ok := catalog().constructors[d.ID]; !ok {
			if d.Method {
				t.Errorf("method lacks gotd constructor: %s", name)
			}
			continue
		}
		t.Run(name, func(t *testing.T) {
			p, err := sampleObject(d, true, map[string]bool{})
			if err != nil {
				t.Fatal(err)
			}
			obj, err := object(d, p, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			b := &bin.Buffer{}
			if err := obj.Encode(b); err != nil {
				t.Fatal(err)
			}
			second, err := newObject(d)
			if err != nil {
				t.Fatal(err)
			}
			// Generic request decoders require the caller to initialize Query.
			for _, f := range d.Fields {
				if f.Type == "!X" {
					native := nativeFields(obj)[f.Name]
					reflect.ValueOf(second).Elem().FieldByName(native).Set(reflect.ValueOf(obj).Elem().FieldByName(native))
				}
			}
			if err := second.Decode(b); err != nil {
				t.Fatal(err)
			}
			if len(b.Buf) != 0 {
				t.Fatal("unconsumed binary input")
			}
			if _, err := Value(reflect.ValueOf(second), 0); err != nil {
				t.Fatal(err)
			}
			if d.Method {
				methods++
				if _, err := resultType(d, reflect.ValueOf(obj)); err != nil {
					t.Fatal(err)
				}
			} else {
				constructors++
			}
		})
	}
	t.Logf("verified %d methods and %d constructors at layer %d", methods, constructors, tg.Layer)
	if methods != MethodCount() {
		t.Fatalf("verified %d/%d methods", methods, MethodCount())
	}
}
func sampleObject(d Definition, all bool, path map[string]bool) (map[string]json.RawMessage, error) {
	if path[d.Name] {
		return nil, fmt.Errorf("required recursion at %s", d.Name)
	}
	path[d.Name] = true
	defer delete(path, d.Name)
	out := map[string]json.RawMessage{}
	for _, f := range d.Fields {
		if f.Type == "#" || (!all && f.Flag != "") {
			continue
		}
		v, err := sampleValue(f.Type, path)
		if err != nil {
			return nil, err
		}
		out[f.Name] = v
	}
	return out, nil
}
func sampleValue(typ string, path map[string]bool) (json.RawMessage, error) {
	if _, ok := vectorType(typ); ok {
		return raw(`[]`), nil
	}
	switch typ {
	case "int", "double":
		return raw(`0`), nil
	case "long":
		return raw(`"0"`), nil
	case "string", "bytes":
		return raw(`""`), nil
	case "Bool":
		return raw(`false`), nil
	case "true":
		return raw(`true`), nil
	case "int128":
		return raw(`"` + strings.Repeat("0", 32) + `"`), nil
	case "int256":
		return raw(`"` + strings.Repeat("0", 64) + `"`), nil
	case "!X":
		return raw(`{"_":"help.getConfig"}`), nil
	}
	candidates := []Definition{}
	for _, d := range catalog().defs {
		if !d.Method && d.Result == typ && !path[d.Name] {
			if _, ok := catalog().constructors[d.ID]; ok {
				candidates = append(candidates, d)
			}
		}
	}
	// Prefer the least complex constructor deterministically.
	sort.Slice(candidates, func(i, j int) bool {
		if len(candidates[i].Fields) != len(candidates[j].Fields) {
			return len(candidates[i].Fields) < len(candidates[j].Fields)
		}
		return candidates[i].Name < candidates[j].Name
	})
	for _, d := range candidates {
		p, err := sampleObject(d, false, path)
		if err != nil {
			continue
		}
		p["_"] = raw(strconv.Quote(d.Name))
		return json.Marshal(p)
	}
	return nil, fmt.Errorf("no finite sample for %s", typ)
}
func TestBytes(t *testing.T) {
	v := reflect.New(reflect.TypeOf([]byte{})).Elem()
	if err := assign(v, "bytes", raw(`"AQID"`), nil, 0); err != nil {
		t.Fatal(err)
	}
	got, err := Value(v, 0)
	if err != nil || got != base64.StdEncoding.EncodeToString([]byte{1, 2, 3}) {
		t.Fatal(got, err)
	}
}

func TestSchemaMatchesGeneratedRegistry(t *testing.T) {
	for name, id := range tg.NamesMap() {
		d, ok := catalog().defs[name]
		if !ok || d.ID != id {
			t.Errorf("embedded schema differs from gotd for %s; run go generate ./internal/tljson", name)
		}
	}
}

func TestFixedIntegersAndLimits(t *testing.T) {
	for _, n := range []int{16, 32} {
		v := reflect.New(reflect.ArrayOf(n, reflect.TypeOf(byte(0)))).Elem()
		text := strings.Repeat("ab", n)
		if err := assign(v, fmt.Sprintf("int%d", n*8), raw(strconv.Quote(text)), nil, 0); err != nil {
			t.Fatal(err)
		}
		out, err := Value(v, 0)
		if err != nil || out != text {
			t.Fatal(out, err)
		}
	}
	v := reflect.New(reflect.TypeOf([]int64{})).Elem()
	if err := assign(v, "Vector<long>", raw(`[null]`), nil, 0); err == nil {
		t.Fatal("null vector element accepted")
	}
	if err := assign(v, "Vector<long>", raw(`[]`), nil, maxDepth+1); err == nil {
		t.Fatal("deep input accepted")
	}
	large := "[" + strings.Repeat(`"0",`, maxVector) + `"0"]`
	if err := assign(v, "Vector<long>", raw(large), nil, 0); err == nil {
		t.Fatal("oversized vector accepted")
	}
	b := &bin.Buffer{}
	b.PutVectorHeader(maxVector + 1)
	if err := (&Response{Type: "Vector<long>"}).Decode(b); err == nil {
		t.Fatal("oversized result vector accepted")
	}
}
