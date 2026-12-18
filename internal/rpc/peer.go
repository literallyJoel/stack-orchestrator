package rpc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
)

// Peer is one end of a stream on which both sides serve methods, call each
// other's and send events, as the core and a plugin do. Each side numbers its
// own requests, so a message with a method and an ID is a request from the
// other side, and one with an ID alone is the reply to one of ours.
type Peer struct {
	stream    *stream
	calls     calls
	done      chan struct{}
	err       error
	ready     chan struct{}
	readyOnce sync.Once
}

// NewPeer serves srv's methods on rw, whose other end can then be called with
// Call. The other side's calls run in a context made from ctx, so its values,
// such as who the caller is, reach srv's methods; srv's ConnContext is not
// used. onEvent receives each event the other side sends, in order, on one
// goroutine. Nothing is sent first: srv's hello is not used.
func NewPeer(ctx context.Context, rw io.ReadWriteCloser, srv *Server, onEvent func(name string, data json.RawMessage)) *Peer {
	p := &Peer{stream: newStream(rw), done: make(chan struct{}), ready: make(chan struct{})}
	go p.stream.writeQueued(json.NewEncoder(rw))
	go p.read(context.WithValue(ctx, peerKey{}, p), srv, deliverEvents(onEvent))
	return p
}

type peerKey struct{}

// PeerFrom returns the Peer a call arrived on, so a method can call back or
// send events to the side that asked, or nil for a call that did not.
func PeerFrom(ctx context.Context) *Peer {
	p, _ := ctx.Value(peerKey{}).(*Peer)
	return p
}

func (p *Peer) read(ctx context.Context, srv *Server, events chan<- event) {
	ctx, cancel := context.WithCancel(ctx)
	defer func() {
		cancel()
		close(events)
		p.stream.close()
		close(p.done)
	}()
	reqs := &requests{srv: srv, stream: p.stream, ctx: ctx}
	dec := json.NewDecoder(bufio.NewReader(p.stream.rw))
	for {
		var m message
		if err := dec.Decode(&m); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				err = errors.New("the connection closed")
			}
			p.err = err
			return
		}
		switch {
		case m.ID != nil && m.Method != "":
			if !reqs.start(m) {
				p.err = errors.New("the other side reused a request ID")
				return
			}
		case m.ID != nil:
			p.calls.deliver(m)
		case m.Method == cancelMethod:
			reqs.cancel(m.Params)
		case m.Method == readyMethod:
			p.readyOnce.Do(func() { close(p.ready) })
		case m.Method == eventMethod:
			if !queueEvent(events, m.Params) {
				p.err = errors.New("events arrived faster than they could be handled")
				return
			}
		}
	}
}

func (p *Peer) write(m message) error {
	p.stream.send(outgoing{msg: m})
	return nil
}

// Call runs the other side's method with args, and decodes its result into
// result unless that is nil, as Client.Call does.
func (p *Peer) Call(ctx context.Context, method string, result any, args ...any) error {
	return p.calls.call(ctx, p, method, result, args)
}

// Send sends the other side an event.
func (p *Peer) Send(name string, data any) error {
	msg, err := newEvent(name, data)
	if err != nil {
		return err
	}
	return p.write(msg)
}

// SendReady tells the other side this end has finished starting, as a plugin
// does when it is ready for calls.
func (p *Peer) SendReady() error {
	return p.write(message{JSONRPC: "2.0", Method: readyMethod})
}

// Ready is closed once the other side sends $/ready, as a plugin does when it
// has finished starting.
func (p *Peer) Ready() <-chan struct{} { return p.ready }

// Done is closed when the stream ends: calls in progress fail, and the
// requests being served are cancelled. Err then says why.
func (p *Peer) Done() <-chan struct{} { return p.done }

// Err says why the stream ended, or is nil while it is open.
func (p *Peer) Err() error {
	select {
	case <-p.done:
		return p.err
	default:
		return nil
	}
}

// Close ends the stream.
func (p *Peer) Close() { p.stream.close() }
