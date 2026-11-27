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

	mu      sync.Mutex
	nextID  uint64
	pending map[uint64]chan message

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
	c := &Client{rw: rw, hello: res.hello, enc: json.NewEncoder(rw), pending: map[uint64]chan message{}, done: make(chan struct{})}
	events := make(chan event, outbox)
	go c.read(r, events)
	go func() {
		for ev := range events {
			if onEvent != nil {
				onEvent(ev.Name, ev.Data)
			}
		}
	}()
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
			c.mu.Lock()
			ch := c.pending[*m.ID]
			delete(c.pending, *m.ID)
			c.mu.Unlock()
			if ch != nil {
				ch <- m
			}
		case m.Method == eventMethod:
			var ev event
			if json.Unmarshal(m.Params, &ev) == nil {
				select {
				case events <- ev:
				default:
					c.fail(errors.New("events arrived faster than the app could handle them"))
					return
				}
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

// Call runs method, such as "StackService.Up", with args, and decodes its
// result into result unless that is nil. An error the method returned comes
// back as an *Error with its message.
func (c *Client) Call(ctx context.Context, method string, result any, args ...any) error {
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
	c.mu.Lock()
	c.nextID++
	id := c.nextID
	c.pending[id] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}()

	if err := c.write(message{JSONRPC: "2.0", ID: &id, Method: method, Params: params}); err != nil {
		return err
	}

	var m message
	select {
	case m = <-ch:
	case <-c.done:
		// read delivers a reply before observing EOF on the same stream.
		select {
		case m = <-ch:
		default:
			return c.err
		}
	case <-ctx.Done():
		params, _ := json.Marshal(cancelRequest{ID: id})
		go func() { _ = c.write(message{JSONRPC: "2.0", Method: cancelMethod, Params: params}) }()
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
