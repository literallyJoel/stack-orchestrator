package rpc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
)

// maxPreamble is how much a client reads before the hello, looking for it,
// before it gives up on the stream.
const maxPreamble = 64 << 10

// Client is one connection to a server.
type Client struct {
	rw    io.ReadWriteCloser
	hello Hello

	writeMu sync.Mutex
	enc     *json.Encoder

	calls calls

	done    chan struct{}
	err     error
	closeMu sync.Once
}

// ProtocolError is a server that speaks another version of the protocol.
type ProtocolError struct{ Hello Hello }

func (e *ProtocolError) Error() string {
	return fmt.Sprintf("the server runs protocol version %d, and this app needs version %d", e.Hello.Protocol, Protocol)
}

// NewClient waits for the server's hello on rw, then serves calls over it.
// onEvent receives each event, in the order the server sent them, on one
// goroutine. Closing rw, or cancelling ctx before the hello, fails the
// connection.
func NewClient(ctx context.Context, rw io.ReadWriteCloser, onEvent func(name string, data json.RawMessage)) (*Client, error) {
	r := bufio.NewReader(rw)
	type result struct {
		hello Hello
		err   error
	}
	got := make(chan result, 1)
	go func() {
		h, err := readHello(r)
		got <- result{h, err}
	}()
	var res result
	select {
	case res = <-got:
	case <-ctx.Done():
		_ = rw.Close()
		<-got
		return nil, ctx.Err()
	}
	if res.err != nil {
		_ = rw.Close()
		return nil, res.err
	}
	if res.hello.Protocol != Protocol {
		_ = rw.Close()
		return nil, &ProtocolError{Hello: res.hello}
	}
	c := &Client{rw: rw, hello: res.hello, enc: json.NewEncoder(rw), done: make(chan struct{})}
	go c.read(r, deliverEvents(onEvent))
	return c, nil
}

// readHello skips lines until the hello. A remote login shell can print
// before the server starts, and those lines are not messages.
func readHello(r *bufio.Reader) (Hello, error) {
	var skipped bytes.Buffer
	for skipped.Len() < maxPreamble {
		var line []byte
		var err error
		for {
			var part []byte
			part, err = r.ReadSlice('\n')
			if skipped.Len()+len(line)+len(part) > maxPreamble {
				return Hello{}, errors.New("the other end is not a Stack Orchestrator server")
			}
			line = append(line, part...)
			if !errors.Is(err, bufio.ErrBufferFull) {
				break
			}
		}
		if trimmed := bytes.TrimSpace(line); len(trimmed) > 0 && trimmed[0] == '{' {
			var m message
			if json.Unmarshal(trimmed, &m) == nil && m.Method == helloMethod {
				var h Hello
				if err := json.Unmarshal(m.Params, &h); err != nil {
					return Hello{}, fmt.Errorf("the server's hello could not be read: %w", err)
				}
				return h, nil
			}
		}
		skipped.Write(line)
		if err != nil {
			text := strings.TrimSpace(skipped.String())
			if text == "" {
				return Hello{}, errors.New("the connection closed before the server answered")
			}
			return Hello{}, fmt.Errorf("the connection closed before the server answered. It printed: %s", text)
		}
	}
	return Hello{}, errors.New("the other end is not a Stack Orchestrator server")
}

func (c *Client) read(r io.Reader, events chan<- event) {
	defer close(events)
	dec := json.NewDecoder(r)
	for {
		var m message
		if err := dec.Decode(&m); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				err = errors.New("the connection to the server closed")
			}
			c.fail(err)
			return
		}
		switch {
		case m.ID != nil:
			c.calls.deliver(m)
		case m.Method == eventMethod:
			if !queueEvent(events, m.Params) {
				c.fail(errors.New("events arrived faster than the app could handle them"))
				return
			}
		case m.Error != nil:
			c.fail(fmt.Errorf("the server reported: %s", m.Error.Message))
			return
		}
	}
}

func (c *Client) fail(err error) {
	c.closeMu.Do(func() {
		c.err = err
		close(c.done)
		_ = c.rw.Close()
	})
}

func (c *Client) Hello() Hello { return c.hello }

// Done is closed when the connection ends. Err then says why.
func (c *Client) Done() <-chan struct{} { return c.done }

func (c *Client) Err() error {
	select {
	case <-c.done:
		return c.err
	default:
		return nil
	}
}

func (c *Client) Close() {
	c.fail(errors.New("the connection was closed"))
}

func (c *Client) write(m message) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if err := c.enc.Encode(m); err != nil {
		c.fail(err)
		return c.Err()
	}
	return nil
}

// SetCaller names who this client calls for, such as the command line, to the
// server's ConnContext. Calls made after it carry the name.
func (c *Client) SetCaller(caller string) error {
	params, _ := json.Marshal(callerParams{Caller: caller})
	return c.write(message{JSONRPC: "2.0", Method: callerMethod, Params: params})
}

// Call runs method, such as "StackService.Up", with args, and decodes its
// result into result unless that is nil. An error the method returned comes
// back as an *Error with its message.
func (c *Client) Call(ctx context.Context, method string, result any, args ...any) error {
	return c.calls.call(ctx, c, method, result, args)
}

// deliverEvents passes the events sent on the returned channel to onEvent, in
// order, on a goroutine of its own, so a slow handler does not hold up the
// replies read after them. Closing the channel stops it.
func deliverEvents(onEvent func(name string, data json.RawMessage)) chan<- event {
	events := make(chan event, outbox)
	go func() {
		for ev := range events {
			if onEvent != nil {
				onEvent(ev.Name, ev.Data)
			}
		}
	}()
	return events
}

// queueEvent queues the event in params, and reports false when the queue is
// full.
func queueEvent(events chan<- event, params json.RawMessage) bool {
	var ev event
	if json.Unmarshal(params, &ev) != nil {
		return true
	}
	select {
	case events <- ev:
		return true
	default:
		return false
	}
}

// endpoint is one end of a stream that makes calls: a Client or a Peer.
type endpoint interface {
	write(message) error
	// Done is closed once no more replies will be read, and Err then says why.
	Done() <-chan struct{}
	Err() error
}

// calls numbers the requests an endpoint sends and matches the replies to
// them.
type calls struct {
	mu      sync.Mutex
	nextID  uint64
	pending map[uint64]chan message
}

func (cs *calls) deliver(m message) {
	cs.mu.Lock()
	ch := cs.pending[*m.ID]
	delete(cs.pending, *m.ID)
	cs.mu.Unlock()
	if ch != nil {
		ch <- m
	}
}

func (cs *calls) call(ctx context.Context, e endpoint, method string, result any, args []any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if args == nil {
		args = []any{}
	}
	params, err := json.Marshal(args)
	if err != nil {
		return fmt.Errorf("%s: %w", method, err)
	}
	ch := make(chan message, 1)
	cs.mu.Lock()
	if cs.pending == nil {
		cs.pending = map[uint64]chan message{}
	}
	cs.nextID++
	id := cs.nextID
	cs.pending[id] = ch
	cs.mu.Unlock()
	defer func() {
		cs.mu.Lock()
		delete(cs.pending, id)
		cs.mu.Unlock()
	}()

	if err := e.write(message{JSONRPC: "2.0", ID: &id, Method: method, Params: params}); err != nil {
		return err
	}

	var m message
	select {
	case m = <-ch:
	case <-e.Done():
		// The reader delivers a reply before observing EOF on the same stream.
		select {
		case m = <-ch:
		default:
			return e.Err()
		}
	case <-ctx.Done():
		params, _ := json.Marshal(cancelRequest{ID: id})
		go func() { _ = e.write(message{JSONRPC: "2.0", Method: cancelMethod, Params: params}) }()
		return ctx.Err()
	}

	if m.Error != nil {
		return m.Error
	}
	if result != nil && len(m.Result) > 0 {
		if err := json.Unmarshal(m.Result, result); err != nil {
			return fmt.Errorf("%s: the server's answer could not be read: %w", method, err)
		}
	}
	return nil
}
