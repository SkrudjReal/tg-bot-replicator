// Package tljson converts schema-shaped JSON to typed gotd requests.
package tljson

//go:generate go run ./generate

import (
	"bufio"
	_ "embed"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tdp"
	"github.com/gotd/td/tg"
)

//go:embed schema.tl
var schemaText string

type Field struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Flag string `json:"flag,omitempty"`
	Bit  int    `json:"bit"`
}
type Definition struct {
	Name   string  `json:"name"`
	ID     uint32  `json:"constructor_id"`
	Method bool    `json:"callable"`
	Fields []Field `json:"fields"`
	Result string  `json:"result_type"`
}
type registry struct {
	defs         map[string]Definition
	byID         map[uint32]Definition
	constructors map[uint32]func() bin.Object
}

var catalog = sync.OnceValue(func() *registry {
	r := &registry{defs: map[string]Definition{}, byID: map[uint32]Definition{}, constructors: tg.TypesConstructorMap()}
	methods := false
	scan := bufio.NewScanner(strings.NewReader(schemaText))
	scan.Buffer(make([]byte, 4096), 1<<20)
	for scan.Scan() {
		line := strings.TrimSpace(strings.SplitN(scan.Text(), "//", 2)[0])
		if line == "---functions---" {
			methods = true
			continue
		}
		if line == "---types---" {
			methods = false
			continue
		}
		if line == "" {
			continue
		}
		sides := strings.SplitN(strings.TrimSuffix(line, ";"), " = ", 2)
		if len(sides) != 2 {
			panic("invalid embedded TL declaration")
		}
		tokens := strings.Fields(sides[0])
		head := strings.SplitN(tokens[0], "#", 2)
		if len(head) != 2 {
			panic("invalid embedded TL constructor")
		}
		id, err := strconv.ParseUint(head[1], 16, 32)
		if err != nil {
			panic(err)
		}
		d := Definition{Name: head[0], ID: uint32(id), Method: methods, Result: sides[1], Fields: []Field{}}
		for _, token := range tokens[1:] {
			if strings.HasPrefix(token, "{") || token == "?" {
				continue
			}
			pair := strings.SplitN(token, ":", 2)
			if len(pair) != 2 {
				panic("unsupported embedded TL field: " + token)
			}
			f := Field{Name: pair[0], Type: pair[1]}
			if conditional := strings.SplitN(f.Type, "?", 2); len(conditional) == 2 {
				flag := strings.SplitN(conditional[0], ".", 2)
				if len(flag) != 2 {
					panic("invalid TL flag")
				}
				f.Flag = flag[0]
				f.Bit, err = strconv.Atoi(flag[1])
				if err != nil {
					panic(err)
				}
				f.Type = conditional[1]
			}
			d.Fields = append(d.Fields, f)
		}
		r.defs[d.Name] = d
		r.byID[d.ID] = d
	}
	if err := scan.Err(); err != nil {
		panic(err)
	}
	return r
})

func Lookup(name string) (Definition, error) {
	d, ok := catalog().defs[name]
	if !ok {
		return Definition{}, fmt.Errorf("unknown TL name %q; use raw_search", name)
	}
	return d, nil
}
func Search(query string, skip, limit int) ([]string, int) {
	list := []string{}
	for name := range catalog().defs {
		if strings.Contains(strings.ToLower(name), strings.ToLower(query)) {
			list = append(list, name)
		}
	}
	sort.Strings(list)
	total := len(list)
	skip = min(max(skip, 0), total)
	return list[skip:min(total, skip+max(limit, 0))], total
}
func MethodCount() int {
	n := 0
	for _, d := range catalog().defs {
		if d.Method {
			n++
		}
	}
	return n
}
func newObject(d Definition) (bin.Object, error) {
	makeObj, ok := catalog().constructors[d.ID]
	if !ok {
		return nil, fmt.Errorf("no generated gotd constructor for %s", d.Name)
	}
	return makeObj(), nil
}
func nativeFields(obj bin.Object) map[string]string {
	fields := map[string]string{}
	if o, ok := obj.(tdp.Object); ok {
		for _, f := range o.TypeInfo().Fields {
			fields[f.SchemaName] = f.Name
		}
	}
	// TypeInfo omits flag words; they are needed to preserve optional zero values.
	for _, name := range []string{"Flags", "Flags2"} {
		if reflect.ValueOf(obj).Elem().FieldByName(name).IsValid() {
			fields[strings.ToLower(name)] = name
		}
	}
	return fields
}
