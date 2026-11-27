package tljson

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"reflect"
	"strconv"
	"strings"

	"github.com/gotd/td/bin"
)

const maxDepth = 32
const maxVector = 10000

// Resolver supplies an explicit {"_":"$target"} constructor for a compatible field.
type Resolver func(reflect.Type) (bin.Object, error)

// Request validates all fields before any network call. TL longs are decimal strings.
func Request(name string, params map[string]json.RawMessage, resolve Resolver) (bin.Object, string, error) {
	d, err := Lookup(name)
	if err != nil {
		return nil, "", err
	}
	if !d.Method {
		return nil, "", errors.New("raw_call requires a TL method, not a constructor")
	}
	obj, err := object(d, params, resolve, 0)
	if err != nil {
		return nil, "", err
	}
	result, err := resultType(d, reflect.ValueOf(obj))
	return obj, result, err
}
func resultType(d Definition, v reflect.Value) (string, error) {
	if d.Result != "X" {
		return d.Result, nil
	}
	fields := nativeFields(v.Interface().(bin.Object))
	for _, f := range d.Fields {
		if f.Type == "!X" {
			q := v.Elem().FieldByName(fields[f.Name])
			if q.IsNil() {
				break
			}
			obj := q.Interface().(bin.Object)
			def, err := definitionOf(obj)
			if err != nil {
				return "", err
			}
			return resultType(def, reflect.ValueOf(obj))
		}
	}
	return "", errors.New("generic method requires a query")
}
func object(d Definition, params map[string]json.RawMessage, resolve Resolver, depth int) (bin.Object, error) {
	if depth > maxDepth {
		return nil, errors.New("TL nesting exceeds 32")
	}
	obj, err := newObject(d)
	if err != nil {
		return nil, err
	}
	fields := nativeFields(obj)
	v := reflect.ValueOf(obj).Elem()
	allowed := map[string]bool{}
	bits := map[string]uint64{}
	for _, f := range d.Fields {
		if f.Type != "#" {
			allowed[f.Name] = true
		}
	}
	for key := range params {
		if !allowed[key] {
			return nil, fmt.Errorf("%s: unknown field %q (flags are derived automatically)", d.Name, key)
		}
	}
	present := map[string]bool{}
	for _, f := range d.Fields {
		if f.Type == "#" {
			continue
		}
		raw, ok := params[f.Name]
		if !ok {
			if f.Flag == "" {
				return nil, fmt.Errorf("%s.%s: required field missing", d.Name, f.Name)
			}
			continue
		}
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return nil, fmt.Errorf("%s.%s: omit absent optional fields instead of null", d.Name, f.Name)
		}
		native, ok := fields[f.Name]
		if !ok {
			return nil, fmt.Errorf("%s.%s: generated field missing", d.Name, f.Name)
		}
		if err := assign(v.FieldByName(native), f.Type, raw, resolve, depth+1); err != nil {
			return nil, fmt.Errorf("%s.%s: %w", d.Name, f.Name, err)
		}
		enabled := f.Type != "true" || v.FieldByName(native).Bool()
		present[f.Name] = enabled
		if f.Flag != "" && enabled {
			bits[f.Flag] |= 1 << f.Bit
		}
	}
	// Several optional fields may share a bit: all payload fields must be present.
	for _, f := range d.Fields {
		if f.Flag != "" && bits[f.Flag]&(1<<f.Bit) != 0 {
			if f.Type != "true" && !present[f.Name] {
				return nil, fmt.Errorf("%s.%s: required by shared %s.%d", d.Name, f.Name, f.Flag, f.Bit)
			}
			if f.Type == "true" {
				if raw, ok := params[f.Name]; ok && string(bytes.TrimSpace(raw)) == "false" {
					return nil, fmt.Errorf("%s.%s: false conflicts with shared flag", d.Name, f.Name)
				}
				v.FieldByName(fields[f.Name]).SetBool(true)
			}
		}
	}
	for flag, bits := range bits {
		native := v.FieldByName(fields[flag])
		if !native.IsValid() {
			return nil, fmt.Errorf("%s: missing flag word %s", d.Name, flag)
		}
		native.SetUint(bits)
	}
	return obj, nil
}
func vectorType(t string) (string, bool) {
	for _, prefix := range []string{"Vector<", "vector<"} {
		if strings.HasPrefix(t, prefix) && strings.HasSuffix(t, ">") {
			return t[len(prefix) : len(t)-1], true
		}
	}
	return "", false
}
func assign(v reflect.Value, t string, raw json.RawMessage, resolve Resolver, depth int) error {
	if depth > maxDepth {
		return errors.New("TL nesting exceeds 32")
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return errors.New("null is not a TL value")
	}
	if elem, ok := vectorType(t); ok {
		var list []json.RawMessage
		if err := json.Unmarshal(raw, &list); err != nil || list == nil {
			return errors.New("expected array")
		}
		if len(list) > maxVector {
			return errors.New("vector exceeds 10000 items")
		}
		if v.Kind() != reflect.Slice {
			return fmt.Errorf("unsupported generated vector %s", v.Type())
		}
		value := reflect.MakeSlice(v.Type(), len(list), len(list))
		for i, item := range list {
			if err := assign(value.Index(i), elem, item, resolve, depth+1); err != nil {
				return fmt.Errorf("item %d: %w", i, err)
			}
		}
		v.Set(value)
		return nil
	}
	switch t {
	case "int":
		var n int32
		if err := json.Unmarshal(raw, &n); err != nil {
			return errors.New("expected signed 32-bit JSON integer")
		}
		v.SetInt(int64(n))
		return nil
	case "long":
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			return errors.New("expected signed 64-bit decimal string")
		}
		if text == "" || strings.TrimSpace(text) != text || strings.HasPrefix(text, "+") {
			return errors.New("invalid signed 64-bit decimal string")
		}
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			return errors.New("invalid signed 64-bit decimal string")
		}
		v.SetInt(n)
		return nil
	case "double":
		var n float64
		if err := json.Unmarshal(raw, &n); err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return errors.New("expected finite JSON number")
		}
		v.SetFloat(n)
		return nil
	case "string":
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return errors.New("expected string")
		}
		v.SetString(s)
		return nil
	case "bytes", "int128", "int256":
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return errors.New("expected encoded string")
		}
		if t == "bytes" {
			b, err := base64.StdEncoding.DecodeString(s)
			if err != nil {
				return errors.New("expected padded standard base64")
			}
			v.SetBytes(b)
			return nil
		}
		b, err := hex.DecodeString(s)
		if err != nil || len(b) != v.Len() {
			return fmt.Errorf("expected %d hex characters", v.Len()*2)
		}
		reflect.Copy(v, reflect.ValueOf(b))
		return nil
	case "true", "Bool":
		var b bool
		if err := json.Unmarshal(raw, &b); err != nil {
			return errors.New("expected boolean")
		}
		v.SetBool(b)
		return nil
	}
	var params map[string]json.RawMessage
	if err := strictObject(raw, &params); err != nil {
		return err
	}
	var name string
	if err := json.Unmarshal(params["_"], &name); err != nil || name == "" {
		return errors.New("nested TL objects require a string _ constructor")
	}
	delete(params, "_")
	var obj bin.Object
	if name == "$target" {
		if len(params) != 0 || resolve == nil {
			return errors.New("invalid $target reference")
		}
		var err error
		obj, err = resolve(v.Type())
		if err != nil {
			return err
		}
	} else {
		d, err := Lookup(name)
		if err != nil {
			return err
		}
		if t == "!X" {
			if !d.Method {
				return errors.New("query requires a TL method")
			}
		} else if d.Method || d.Result != t {
			return fmt.Errorf("constructor %s does not produce %s", name, t)
		}
		obj, err = object(d, params, resolve, depth+1)
		if err != nil {
			return err
		}
	}
	value := reflect.ValueOf(obj)
	if value.Type().AssignableTo(v.Type()) {
		v.Set(value)
		return nil
	}
	if v.Kind() == reflect.Struct && value.Elem().Type() == v.Type() {
		v.Set(value.Elem())
		return nil
	}
	return fmt.Errorf("constructor is incompatible with generated %s", v.Type())
}

// strictObject rejects duplicate keys rather than silently choosing a value.
func strictObject(raw []byte, out *map[string]json.RawMessage) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	token, err := dec.Token()
	if err != nil || token != json.Delim('{') {
		return errors.New("expected TL object")
	}
	result := map[string]json.RawMessage{}
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return errors.New("invalid TL object")
		}
		key, ok := token.(string)
		if !ok {
			return errors.New("invalid field name")
		}
		if _, exists := result[key]; exists {
			return fmt.Errorf("duplicate field %q", key)
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return errors.New("invalid field value")
		}
		result[key] = v
	}
	if _, err = dec.Token(); err != nil {
		return errors.New("invalid TL object")
	}
	if _, err = dec.Token(); err != io.EOF {
		return errors.New("trailing JSON input")
	}
	*out = result
	return nil
}
