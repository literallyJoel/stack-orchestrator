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
	methods map[string]handler
	forward Forwarder

	// ConnContext, when set, gives the context a connection's calls run in,
	// from the caller its client names with Client.SetCaller, or "" until it
	// names one. It works like http.Server's, so methods can tell who called.
	ConnContext func(ctx context.Context, caller string) context.Context

	mu    sync.Mutex
	conns map[*stream]struct{}
}

func NewServer(hello func() Hello) *Server {
	return &Server{hello: hello, methods: map[string]handler{}, conns: map[*stream]struct{}{}}
}

// Register serves svc's exported methods under name, as "name.Method".
func (s *Server) Register(name string, svc any) {
	v := reflect.ValueOf(svc)
	for i := range v.NumMethod() {
		s.Handle(name+"."+v.Type().Method(i).Name, v.Method(i).Interface())
	}
}

// Handle serves the function fn as method, for names that are not a Go
// service's, such as the core API's "jobs.start". Its arguments may start
// with a context, and its results must be nothing, a value, an error, or a
// value and an error. Serving a name twice panics, since the later handler
// would silently replace the earlier one.
func (s *Server) Handle(method string, fn any) {
	v := reflect.ValueOf(fn)
	if err := checkResults(v.Type()); err != nil {
		panic(fmt.Sprintf("rpc: %s: %v", method, err))
	}
	if _, ok := s.methods[method]; ok {
		panic("rpc: " + method + " is already served")
	}
	s.methods[method] = describeHandler(v)
}

// Forwarder serves a call to a method the server has no handler for, such as
// a plugin's "<id>.<Method>", from its arguments as they arrived. Its result
// goes back as it is, and an *Error it returns keeps its code and data.
type Forwarder func(ctx context.Context, method string, args []json.RawMessage) (json.RawMessage, error)

// Forward serves the methods that are not registered with fn. They are not
// listed by Methods, so they stay out of the server's contract.
func (s *Server) Forward(fn Forwarder) { s.forward = fn }

// Call runs a method as a client's request would, in ctx, with its arguments
// as they arrived, so code inside the server can call the services on behalf
// of a client it serves. A failure is an *Error.
func (s *Server) Call(ctx context.Context, method string, args []json.RawMessage) (json.RawMessage, error) {
	params, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	resp := s.call(ctx, message{Method: method, Params: params})
	if resp.Error != nil {
		return nil, resp.Error
	}
	return resp.Result, nil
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
	msg, err := newEvent(name, data)
	if err != nil {
		log.Printf("rpc: event %s: %v", name, err)
		return
	}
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

// stream writes a connection's messages from a queue, so that sending an event
// never waits on a slow reader.
type stream struct {
	rw   io.ReadWriteCloser
	out  chan outgoing
	once sync.Once
	done chan struct{}
}

func newStream(rw io.ReadWriteCloser) *stream {
	return &stream{rw: rw, out: make(chan outgoing, outbox), done: make(chan struct{})}
}

type outgoing struct {
	msg     message
	written chan struct{}
}

func (c *stream) writeReply(m message) {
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

func (c *stream) send(m outgoing) {
	select {
	case <-c.done:
	case c.out <- m:
	default:
		log.Printf("rpc: a client fell too far behind and was disconnected")
		c.close()
	}
}

func (c *stream) close() {
	c.once.Do(func() {
		close(c.done)
		_ = c.rw.Close()
	})
}

// writeQueued writes the queued messages until the stream closes.
func (c *stream) writeQueued(enc *json.Encoder) {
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
}

// ServeConn serves one client until its stream ends.
func (s *Server) ServeConn(rw io.ReadWriteCloser) {
	c := newStream(rw)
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
	go c.writeQueued(enc)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reqs := &requests{srv: s, stream: c, ctx: s.connContext(ctx, "")}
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
		switch {
		case req.ID != nil:
			if !reqs.start(req) {
				return
			}
		case req.Method == cancelMethod:
			reqs.cancel(req.Params)
		case req.Method == callerMethod:
			var p callerParams
			if json.Unmarshal(req.Params, &p) == nil {
				reqs.ctx = s.connContext(ctx, p.Caller)
			}
		}
	}
}

func (s *Server) connContext(ctx context.Context, caller string) context.Context {
	if s.ConnContext == nil {
		return ctx
	}
	return s.ConnContext(ctx, caller)
}

// requests runs the requests a stream receives on srv, each on a goroutine of
// its own, until the other side cancels them or ctx ends.
type requests struct {
	srv    *Server
	stream *stream
	ctx    context.Context
	active sync.Map // request ID -> context.CancelFunc
}

// start runs req and queues its reply. A request whose ID is still running
// gets an error, and start reports false so the stream can be ended.
func (r *requests) start(req message) bool {
	callCtx, finish := context.WithCancel(r.ctx)
	id := *req.ID
	if _, exists := r.active.LoadOrStore(id, finish); exists {
		finish()
		r.stream.writeReply(message{JSONRPC: "2.0", Error: errorf(codeInvalidRequest, "duplicate request ID %d", id)})
		return false
	}
	go func() {
		defer finish()
		defer r.active.Delete(id)
		hook := &replyHook{}
		resp := r.srv.call(context.WithValue(callCtx, replyKey{}, hook), req)
		r.stream.writeReply(resp)
		if hook.finish != nil {
			hook.finish()
		}
	}()
	return true
}

// cancel handles $/cancelRequest.
func (r *requests) cancel(params json.RawMessage) {
	var ref cancelRequest
	if json.Unmarshal(params, &ref) == nil {
		if cancel, ok := r.active.Load(ref.ID); ok {
			cancel.(context.CancelFunc)()
		}
	}
}

func (s *Server) call(ctx context.Context, req message) (resp message) {
	resp = message{JSONRPC: "2.0", ID: req.ID}
	method, ok := s.methods[req.Method]
	if !ok && s.forward == nil {
		resp.Error = errorf(CodeMethodNotFound, "the server has no method %s", req.Method)
		return resp
	}
	var raw []json.RawMessage
	if len(req.Params) > 0 && string(req.Params) != "null" {
		if err := json.Unmarshal(req.Params, &raw); err != nil {
			resp.Error = errorf(CodeInvalidParams, "%s takes its arguments as an array", req.Method)
			return resp
		}
	}
	defer func() {
		if p := recover(); p != nil {
			log.Printf("rpc: %s panicked: %v\n%s", req.Method, p, debug.Stack())
			resp.Result = nil
			resp.Error = errorf(codeInternal, "the server failed while running %s: %v", req.Method, p)
		}
	}()
	if !ok {
		result, err := s.forward(ctx, req.Method, raw)
		if err != nil {
			resp.Error = serviceError(err)
		} else {
			resp.Result = result
		}
		return resp
	}
	params := method.signature.Params
	if len(raw) != len(params) {
		resp.Error = errorf(CodeInvalidParams, "%s takes %d arguments, not %d", req.Method, len(params), len(raw))
		return resp
	}
	args := make([]reflect.Value, 0, method.fn.Type().NumIn())
	if method.withContext {
		args = append(args, reflect.ValueOf(ctx))
	}
	for i, param := range params {
		arg := reflect.New(param)
		if err := json.Unmarshal(raw[i], arg.Interface()); err != nil {
			resp.Error = errorf(CodeInvalidParams, "%s argument %d: %v", req.Method, i+1, err)
			return resp
		}
		args = append(args, arg.Elem())
	}

	out := method.fn.Call(args)
	var result any
	for _, v := range out {
		if v.Type() == errorType {
			if !v.IsNil() {
				resp.Error = serviceError(v.Interface().(error))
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

// serviceError is the reply to a method that failed with err. An *Error in
// err's chain, such as one a forwarded call returned, keeps its code and data.
func serviceError(err error) *Error {
	if e, ok := errors.AsType[*Error](err); ok {
		return &Error{Code: e.Code, Message: err.Error(), Data: e.Data}
	}
	return &Error{Code: codeService, Message: err.Error()}
}
