package coreapi

import (
	"sync"

	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
)

// Each API owns its subscriptions. A stream that may watch named events
// still needs a separate capability to receive forwarded events.
type subscriptions struct {
	mu     sync.Mutex
	byPeer map[*rpc.Peer]map[string]bool
}

func (s *subscriptions) replace(peer *rpc.Peer, names []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(names) == 0 {
		delete(s.byPeer, peer)
		return
	}
	if s.byPeer == nil {
		s.byPeer = make(map[*rpc.Peer]map[string]bool)
	}
	events := make(map[string]bool, len(names))
	for _, name := range names {
		events[name] = true
	}
	s.byPeer[peer] = events
}

func (s *subscriptions) watch(peer *rpc.Peer, name string, on bool) {
	if on {
		s.replace(peer, []string{name})
	} else {
		s.replace(peer, nil)
	}
}

func (s *subscriptions) recipients(name string) []*rpc.Peer {
	s.mu.Lock()
	defer s.mu.Unlock()
	var peers []*rpc.Peer
	for peer, names := range s.byPeer {
		select {
		case <-peer.Done():
			delete(s.byPeer, peer)
		default:
			if names[name] {
				peers = append(peers, peer)
			}
		}
	}
	return peers
}

func (s *subscriptions) publish(name string, data any) {
	for _, peer := range s.recipients(name) {
		_ = peer.Send(name, data)
	}
}
