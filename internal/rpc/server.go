package rpc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"reflect"
	"runtime/debug"
	"sort"
	"sync"
)

// outbox is how many messages a connection may have waiting to be written.
// A client that falls this far behind is disconnected rather than allowed to
// hold up the jobs and agents that send events; it reconnects and reloads.
const outbox = 1024

var errorType = reflect.TypeFor[error]()

// Server serves registered services' exported methods, named
// "Service.Method", and sends events to every connected client.
type Server struct {
	hello   func() Hello
	methods map[string]reflect.Value

	mu    sync.Mutex
	conns map[*serverConn]struct{}
}

func NewServer(hello func() Hello) *Server {
	return &Server{hello: hello, methods: map[string]reflect.Value{}, conns: map[*serverConn]struct{}{}}
}

// Register serves svc's exported methods under name. Each method's results
// must be nothing, a value, an error, or a value and an error.
func (s *Server) Register(name string, svc any) {
	v := reflect.ValueOf(svc)
	t := v.Type()
	for i := range t.NumMethod() {
		m := t.Method(i)
		if err := checkResults(m.Type); err != nil {
			panic(fmt.Sprintf("rpc: %s.%s: %v", name, m.Name, err))
		}
		s.methods[name+"."+m.Name] = v.Method(i)
	}
}

func (s *Server) Methods() []string {
	names := make([]string, 0, len(s.methods))
	for name := range s.methods {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func checkResults(t reflect.Type) error {
	switch t.NumOut() {
	case 0, 1:
		return nil
	case 2:
		if t.Out(1) != errorType {
			return errors.New("a second result must be an error")
		}
		return nil
	default:
		return errors.New("too many results")
	}
}

// Serve accepts connections until l is closed.
func (s *Server) Serve(l net.Listener) error {
	for {
		conn, err := l.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		go s.ServeConn(conn)
	}
}

// Broadcast sends an event to every connected client.
func (s *Server) Broadcast(name string, data any) {
	raw, err := json.Marshal(data)
	if err != nil {
		log.Printf("rpc: event %s: %v", name, err)
		return
	}
	params, _ := json.Marshal(event{Name: name, Data: raw})
	msg := message{JSONRPC: "2.0", Method: eventMethod, Params: params}
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.conns {
		c.send(outgoing{msg: msg})
	}
}

func (s *Server) Clients() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.conns)
}

type serverConn struct {
	rw   io.ReadWriteCloser
	out  chan outgoing
	once sync.Once
	done chan struct{}
}

type outgoing struct {
	msg     message
	written chan struct{}
}

func (c *serverConn) writeReply(m message) {
	written := make(chan struct{})
	c.send(outgoing{msg: m, written: written})
	select {
	case <-written:
	case <-c.done:
	}
}

type replyKey struct{}
type replyHook struct{ finish func() }

// AfterReply runs fn after the reply is written or the caller disconnects.
// Direct Go calls without an RPC context run it immediately.
func AfterReply(ctx context.Context, fn func()) {
	if hook, ok := ctx.Value(replyKey{}).(*replyHook); ok {
		hook.finish = fn
	} else {
		fn()
	}
}

func (c *serverConn) send(m outgoing) {
	select {
	case <-c.done:
	case c.out <- m:
	default:
		log.Printf("rpc: a client fell too far behind and was disconnected")
		c.close()
	}
}

func (c *serverConn) close() {
	c.once.Do(func() {
		close(c.done)
		_ = c.rw.Close()
	})
}

// ServeConn serves one client until its stream ends.
func (s *Server) ServeConn(rw io.ReadWriteCloser) {
	c := &serverConn{rw: rw, out: make(chan outgoing, outbox), done: make(chan struct{})}
	defer c.close()

	s.mu.Lock()
	s.conns[c] = struct{}{}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.conns, c)
		s.mu.Unlock()
	}()

	hello, _ := json.Marshal(s.hello())
	enc := json.NewEncoder(rw)
	if err := enc.Encode(message{JSONRPC: "2.0", Method: helloMethod, Params: hello}); err != nil {
		return
	}

	go func() {
		for {
			select {
			case <-c.done:
				return
			case m := <-c.out:
				if err := enc.Encode(m.msg); err != nil {
					c.close()
					return
				}
				if m.written != nil {
					close(m.written)
				}
			}
		}
	}()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var active sync.Map // request ID -> context.CancelFunc
	dec := json.NewDecoder(bufio.NewReader(rw))
	for {
		var req message
		if err := dec.Decode(&req); err != nil {
			var syntax *json.SyntaxError
			if errors.As(err, &syntax) {
				c.writeReply(message{JSONRPC: "2.0", Error: errorf(codeParse, "parse error: %v", err)})
			}
			return
		}
		if req.ID == nil {
			if req.Method == cancelMethod {
				var ref cancelRequest
				if json.Unmarshal(req.Params, &ref) == nil {
					if cancel, ok := active.Load(ref.ID); ok {
						cancel.(context.CancelFunc)()
					}
				}
			}
			continue
		}
		callCtx, finish := context.WithCancel(ctx)
		id := *req.ID
		if _, exists := active.LoadOrStore(id, finish); exists {
			finish()
			c.writeReply(message{JSONRPC: "2.0", Error: errorf(codeInvalidRequest, "duplicate request ID %d", id)})
			return
		}
		go func() {
			defer finish()
			defer active.Delete(id)
			hook := &replyHook{}
			resp := s.call(context.WithValue(callCtx, replyKey{}, hook), req)
			c.writeReply(resp)
			if hook.finish != nil {
				hook.finish()
			}
		}()
	}
}

func (s *Server) call(ctx context.Context, req message) (resp message) {
	resp = message{JSONRPC: "2.0", ID: req.ID}
	method, ok := s.methods[req.Method]
	if !ok {
		resp.Error = errorf(CodeMethodNotFound, "the server has no method %s", req.Method)
		return resp
	}
	t := method.Type()
	var raw []json.RawMessage
	if len(req.Params) > 0 && string(req.Params) != "null" {
		if err := json.Unmarshal(req.Params, &raw); err != nil {
			resp.Error = errorf(codeInvalidParams, "%s takes its arguments as an array", req.Method)
			return resp
		}
	}
	offset := 0
	if t.NumIn() > 0 && t.In(0) == reflect.TypeFor[context.Context]() {
		offset = 1
	}
	if len(raw) != t.NumIn()-offset {
		resp.Error = errorf(codeInvalidParams, "%s takes %d arguments, not %d", req.Method, t.NumIn()-offset, len(raw))
		return resp
	}
	args := make([]reflect.Value, t.NumIn())
	if offset != 0 {
		args[0] = reflect.ValueOf(ctx)
	}
	for i := range raw {
		arg := reflect.New(t.In(i + offset))
		if err := json.Unmarshal(raw[i], arg.Interface()); err != nil {
			resp.Error = errorf(codeInvalidParams, "%s argument %d: %v", req.Method, i+1, err)
			return resp
		}
		args[i+offset] = arg.Elem()
	}

	defer func() {
		if p := recover(); p != nil {
			log.Printf("rpc: %s panicked: %v\n%s", req.Method, p, debug.Stack())
			resp.Result = nil
			resp.Error = errorf(codeInternal, "the server failed while running %s: %v", req.Method, p)
		}
	}()
	out := method.Call(args)
	var result any
	for _, v := range out {
		if v.Type() == errorType {
			if !v.IsNil() {
				resp.Error = &Error{Code: codeService, Message: v.Interface().(error).Error()}
				return resp
			}
			continue
		}
		result = v.Interface()
	}
	b, err := json.Marshal(result)
	if err != nil {
		resp.Error = errorf(codeInternal, "%s returned a value that could not be sent: %v", req.Method, err)
		return resp
	}
	resp.Result = b
	return resp
}
