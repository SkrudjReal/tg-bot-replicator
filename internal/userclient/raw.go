package userclient

import (
	"context"
	"fmt"
	"reflect"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"tg-bot-replicator/internal/agentmcp"
	"tg-bot-replicator/internal/tljson"
)

func describe(name string) (Object, error) {
	d, err := tljson.Lookup(name)
	if err != nil {
		return nil, err
	}
	return Object{"layer": tg.Layer, "name": d.Name, "constructor_id": fmt.Sprintf("0x%08x", d.ID), "fields": d.Fields, "callable": d.Method, "result_type": d.Result, "method_count": tljson.MethodCount(), "scope": "raw methods use explicit parameters; named tools remain target-bound", "encoding": Object{"long": "decimal string", "bytes": "padded standard base64", "int128_int256": "hex string", "object": "_ constructor name; $target resolves to configured InputPeer/InputUser", "flags": "derived from field presence; shared payload fields must be supplied together"}}, nil
}
func (s *Service) raw(ctx context.Context, name string, a agentmcp.Args) (any, error) {
	switch name {
	case "raw_search":
		matched, total := tljson.Search(a.Query, a.Skip, a.Limit)
		return Object{"layer": tg.Layer, "total": total, "names": matched, "next_skip": min(total, a.Skip+len(matched)), "method_count": tljson.MethodCount()}, nil
	case "raw_describe":
		return describe(a.Method)
	default:
		return tljson.Invoke(ctx, s.api.Invoker(), a.Method, a.Params, func(expected reflect.Type) (bin.Object, error) {
			for _, obj := range []bin.Object{s.peer(), s.user()} {
				if reflect.TypeOf(obj).AssignableTo(expected) {
					return obj, nil
				}
			}
			return nil, fmt.Errorf("$target requires an InputPeer or InputUser field, got %s", expected)
		})
	}
}
