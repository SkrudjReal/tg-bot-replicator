// Schema fixture generation is adapted from GTG internal/bootstrap/fake.go
// (https://github.com/i-execute/GTG, revision 5c3f3c11d99c).
//
// MIT License
// Copyright (c) 2026 i-execute
//
// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to deal
// in the Software without restriction, including without limitation the rights
// to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
// copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:
//
// The above copyright notice and this permission notice shall be included in all
// copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
// OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
// SOFTWARE.

package gtgproto

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/i-execute/GTG/client"
	"github.com/i-execute/GTG/core"
	"github.com/i-execute/GTG/schema"
	"github.com/i-execute/GTG/tl"
)

// This fixture uses only GTG's public crypto and schema APIs. It accepts a
// synthetic shared key on loopback; it cannot authorize a Telegram account.
// Keep it in _test.go so neither bot nor MCP binaries contain a fake endpoint.
type fixtureServer struct {
	listener net.Listener
	key      []byte
	salt     [8]byte
	mu       sync.Mutex
	peers    map[*fixturePeer]struct{}
	last     *fixturePeer
	handler  func(tl.Dynamic) ([]byte, error)
	wg       sync.WaitGroup
	closed   bool
	Requests atomic.Int64
}

type fixturePeer struct {
	conn    net.Conn
	rx, tx  *core.MTProto
	mu      sync.Mutex // Protects tx, session, sequence and writes, including pushes.
	session [8]byte
	seq     uint32
	msgID   uint64
}

func newFixtureServer() (*fixtureServer, client.Config, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, client.Config{}, err
	}
	key := make([]byte, 256)
	for i := range key {
		key[i] = byte(i + 1)
	}
	s := &fixtureServer{listener: listener, key: key, salt: [8]byte{5}, peers: make(map[*fixturePeer]struct{})}
	s.wg.Add(1)
	go s.accept()
	return s, client.Config{Endpoint: listener.Addr().String(), Transport: client.Intermediate, AuthKey: append([]byte(nil), key...), ServerSalt: s.salt, APIID: 123, APIHash: []byte("synthetic-hash"), DC: 2, DeviceModel: "test", SystemVersion: "Go", AppVersion: "test", Language: "en"}, nil
}

func (s *fixtureServer) Addr() string { return s.listener.Addr().String() }

func (s *fixtureServer) SetHandler(handler func(tl.Dynamic) ([]byte, error)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.handler = handler
}

func (s *fixtureServer) Close() error {
	s.mu.Lock()
	s.closed = true
	err := s.listener.Close()
	for peer := range s.peers {
		_ = peer.conn.Close()
	}
	s.mu.Unlock()
	s.wg.Wait()
	clear(s.key)
	return err
}

func (s *fixtureServer) accept() {
	defer s.wg.Done()
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		rx, _ := core.NewMTProto(s.key)
		tx, _ := core.NewMTProto(s.key)
		peer := &fixturePeer{conn: conn, rx: rx, tx: tx}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			_ = conn.Close()
			rx.Destroy()
			tx.Destroy()
			return
		}
		s.peers[peer] = struct{}{}
		s.wg.Add(1)
		s.mu.Unlock()
		go func() {
			defer s.wg.Done()
			defer func() {
				_ = conn.Close()
				s.mu.Lock()
				delete(s.peers, peer)
				s.mu.Unlock()
				peer.mu.Lock()
				rx.Destroy()
				tx.Destroy()
				peer.mu.Unlock()
			}()
			s.serve(peer)
		}()
	}
}

func (s *fixtureServer) serve(peer *fixturePeer) {
	var header [4]byte
	if _, err := io.ReadFull(peer.conn, header[:]); err != nil || binary.LittleEndian.Uint32(header[:]) != 0xeeeeeeee {
		return
	}
	for {
		if _, err := io.ReadFull(peer.conn, header[:]); err != nil {
			return
		}
		n := binary.LittleEndian.Uint32(header[:])
		if n < 40 || n > 1<<20 {
			return
		}
		packet := make([]byte, n)
		if _, err := io.ReadFull(peer.conn, packet); err != nil {
			return
		}
		plain, err := peer.rx.OpenInPlace(packet, core.ClientToServer)
		if err != nil || len(plain) < 32 {
			return
		}
		length := int(binary.LittleEndian.Uint32(plain[28:32]))
		if length < 4 || length > len(plain)-32 {
			return
		}
		peer.mu.Lock()
		copy(peer.session[:], plain[8:16])
		peer.mu.Unlock()
		s.mu.Lock()
		s.last = peer
		s.mu.Unlock()
		err = s.dispatch(peer, binary.LittleEndian.Uint64(plain[16:24]), plain[32:32+length])
		clear(packet)
		if err != nil {
			return
		}
	}
}

func (s *fixtureServer) dispatch(peer *fixturePeer, id uint64, body []byte) error {
	if len(body) < 4 {
		return io.ErrUnexpectedEOF
	}
	switch binary.LittleEndian.Uint32(body[:4]) {
	case 0x73f1f8dc: // msg_container: preserve each inner request's correlation ID.
		if len(body) < 8 {
			return io.ErrUnexpectedEOF
		}
		count := binary.LittleEndian.Uint32(body[4:8])
		body = body[8:]
		for i := uint32(0); i < count; i++ {
			if len(body) < 16 {
				return io.ErrUnexpectedEOF
			}
			n := int(binary.LittleEndian.Uint32(body[12:16]))
			if n < 4 || n > len(body)-16 {
				return io.ErrUnexpectedEOF
			}
			if err := s.dispatch(peer, binary.LittleEndian.Uint64(body[:8]), body[16:16+n]); err != nil {
				return err
			}
			body = body[16+n:]
		}
		return nil
	case 0x62d6b459: // msgs_ack
		return nil
	case 0x7abe77ec, 0xf3427b8c: // ping / ping_delay_disconnect
		if len(body) < 12 {
			return io.ErrUnexpectedEOF
		}
		pong := make([]byte, 20)
		binary.LittleEndian.PutUint32(pong, 0x347773c5)
		binary.LittleEndian.PutUint64(pong[4:], id)
		copy(pong[12:], body[4:12])
		return s.send(peer, pong)
	}
	request, unknown, err := schema.Builtin().Decode(body)
	if err != nil || unknown != nil {
		return fmt.Errorf("fixture cannot decode request: %w", err)
	}
	for request.Name == "invokeWithLayer" || request.Name == "initConnection" {
		query, ok := request.Fields["query"].(tl.Dynamic)
		if !ok {
			return errors.New("fixture request has no query")
		}
		request = query
	}
	s.Requests.Add(1)
	s.mu.Lock()
	handler := s.handler
	s.mu.Unlock()
	if handler == nil {
		handler = fixtureResultForRequest
	}
	result, err := handler(request)
	if err != nil {
		return err
	}
	rpc := make([]byte, 12+len(result))
	binary.LittleEndian.PutUint32(rpc, 0xf35c6d01)
	binary.LittleEndian.PutUint64(rpc[4:], id)
	copy(rpc[12:], result)
	return s.send(peer, rpc)
}

func (s *fixtureServer) Push(value tl.Dynamic) error {
	body, err := schema.Builtin().Encode(value)
	if err != nil {
		return err
	}
	s.mu.Lock()
	peer := s.last
	s.mu.Unlock()
	if peer == nil {
		return errors.New("fixture has no connected client")
	}
	return s.send(peer, body)
}

func (s *fixtureServer) send(peer *fixturePeer, body []byte) error {
	peer.mu.Lock()
	defer peer.mu.Unlock()
	packet := make([]byte, 24+32+len(body), 24+32+len(body)+64)
	plain := packet[24:]
	copy(plain, s.salt[:])
	copy(plain[8:], peer.session[:])
	now := time.Now()
	id := uint64(now.Unix())<<32 | (uint64(now.Nanosecond())<<32)/1e9
	peer.msgID = max(id&^3|1, peer.msgID+4)
	peer.seq++
	binary.LittleEndian.PutUint64(plain[16:], peer.msgID)
	binary.LittleEndian.PutUint32(plain[24:], peer.seq)
	binary.LittleEndian.PutUint32(plain[28:], uint32(len(body)))
	copy(plain[32:], body)
	packet, err := peer.tx.SealInPlace(packet, core.ServerToClient)
	if err != nil {
		return err
	}
	var header [4]byte
	binary.LittleEndian.PutUint32(header[:], uint32(len(packet)))
	buffers := net.Buffers{header[:], packet}
	_, err = buffers.WriteTo(peer.conn)
	clear(packet)
	return err
}

func fixtureResultForRequest(req tl.Dynamic) ([]byte, error) { return fixtureResult(req.Name) }

func fixtureResult(method string) ([]byte, error) {
	s := schema.Builtin()
	decl, ok := s.Declaration(method)
	if !ok {
		return nil, fmt.Errorf("unknown fixture method %s", method)
	}
	value, err := fixtureValue(decl.Result, 0)
	if err != nil {
		return nil, err
	}
	return s.Encode(value)
}

// Build required fields from the accepted schema instead of tying the fixture
// to one layer's Config constructor. Optional fields remain absent.
func fixtureValue(result string, depth int) (tl.Dynamic, error) {
	if depth > 8 {
		return tl.Dynamic{}, errors.New("fixture schema recursion limit")
	}
	for _, decl := range schema.Builtin().Result(result) {
		if decl.Function {
			continue
		}
		value := tl.Dynamic{Name: decl.Name, Fields: make(map[string]any)}
		for _, field := range decl.Fields {
			if field.Flag >= 0 {
				continue
			}
			var err error
			switch field.Type {
			case "#", "int":
				value.Fields[field.Name] = int32(0)
			case "long":
				value.Fields[field.Name] = int64(0)
			case "double":
				value.Fields[field.Name] = float64(0)
			case "string":
				value.Fields[field.Name] = ""
			case "bytes":
				value.Fields[field.Name] = []byte{}
			default:
				if strings.HasPrefix(field.Type, "Vector<") || strings.HasPrefix(field.Type, "vector<") {
					value.Fields[field.Name] = []any{}
				} else {
					value.Fields[field.Name], err = fixtureValue(field.Type, depth+1)
				}
			}
			if err != nil {
				return tl.Dynamic{}, err
			}
		}
		return value, nil
	}
	return tl.Dynamic{}, fmt.Errorf("no fixture constructor for %s", result)
}
