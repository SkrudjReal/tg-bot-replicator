package tljson

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tdp"
	"github.com/gotd/td/tg"
)

// Invoke uses the generated request's binary codec and the schema's result type.
func Invoke(ctx context.Context, rpc tg.Invoker, name string, params map[string]json.RawMessage, resolve Resolver) (any, error) {
	request, result, err := Request(name, params, resolve)
	if err != nil {
		return nil, err
	}
	decoder := &Response{Type: result}
	if err := rpc.Invoke(ctx, request, decoder); err != nil {
		return nil, err
	}
	return Value(reflect.ValueOf(decoder.Value), 0)
}

type Response struct {
	Type  string
	Value any
}

func (r *Response) Decode(b *bin.Buffer) error {
	value, err := decodeResult(b, r.Type, 0)
	if err == nil {
		r.Value = value
	}
	return err
}
func decodeResult(b *bin.Buffer, t string, depth int) (any, error) {
	if depth > maxDepth {
		return nil, errors.New("response nesting exceeds 32")
	}
	if elem, ok := vectorType(t); ok {
		n, err := b.VectorHeader()
		if err != nil {
			return nil, err
		}
		if n < 0 || n > maxVector {
			return nil, errors.New("response vector exceeds 10000 items")
		}
		out := make([]any, n)
		for i := range out {
			out[i], err = decodeResult(b, elem, depth+1)
			if err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	switch t {
	case "Bool":
		return b.Bool()
	case "int":
		return b.Int()
	case "long":
		return b.Long()
	case "double":
		return b.Double()
	case "string":
		return b.String()
	case "bytes":
		return b.Bytes()
	case "int128":
		return b.Int128()
	case "int256":
		return b.Int256()
	}
	id, err := b.PeekID()
	if err != nil {
		return nil, err
	}
	d, ok := catalog().byID[id]
	if !ok || d.Method || d.Result != t {
		return nil, fmt.Errorf("unexpected result constructor 0x%08x for %s", id, t)
	}
	obj, err := newObject(d)
	if err != nil {
		return nil, err
	}
	if err := obj.Decode(b); err != nil {
		return nil, err
	}
	return obj, nil
}
func definitionOf(obj bin.Object) (Definition, error) {
	o, ok := obj.(tdp.Object)
	if !ok {
		return Definition{}, errors.New("missing generated TL type information")
	}
	return Lookup(o.TypeInfo().Name)
}

// Value preserves TL names and exact longs instead of round-tripping through float64.
func Value(v reflect.Value, depth int) (any, error) {
	if !v.IsValid() {
		return nil, nil
	}
	if depth > maxDepth {
		return nil, errors.New("result nesting exceeds 32")
	}
	for v.Kind() == reflect.Interface || v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return nil, nil
		}
		v = v.Elem()
	}
	switch v.Kind() {
	case reflect.Struct:
		if !v.CanAddr() {
			copy := reflect.New(v.Type())
			copy.Elem().Set(v)
			v = copy.Elem()
		}
		o, ok := v.Addr().Interface().(tdp.Object)
		if !ok {
			return nil, fmt.Errorf("unsupported result struct %s", v.Type())
		}
		info := o.TypeInfo()
		out := map[string]any{"_": info.Name}
		for _, f := range info.Fields {
			if !f.Null && f.SchemaName != "flags" && f.SchemaName != "flags2" {
				value, err := Value(v.FieldByName(f.Name), depth+1)
				if err != nil {
					return nil, err
				}
				out[f.SchemaName] = value
			}
		}
		return out, nil
	case reflect.Int64:
		return strconv.FormatInt(v.Int(), 10), nil
	case reflect.Uint64:
		return strconv.FormatUint(v.Uint(), 10), nil
	case reflect.Array:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			b := make([]byte, v.Len())
			reflect.Copy(reflect.ValueOf(b), v)
			return hex.EncodeToString(b), nil
		}
	case reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			return base64.StdEncoding.EncodeToString(v.Bytes()), nil
		}
		out := make([]any, v.Len())
		for i := range out {
			value, err := Value(v.Index(i), depth+1)
			if err != nil {
				return nil, err
			}
			out[i] = value
		}
		return out, nil
	case reflect.Bool, reflect.Int, reflect.Int32, reflect.Uint32, reflect.Float64, reflect.String:
		return v.Interface(), nil
	}
	return nil, fmt.Errorf("unsupported result value %s", v.Type())
}
