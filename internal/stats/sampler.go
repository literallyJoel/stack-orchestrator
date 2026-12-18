package stats

import (
	"context"
	"sync"
	"time"
)

// Sampler publishes a sample every interval while something watches, and for
// grace after the last watcher leaves, so a client that reconnects keeps it.
type Sampler struct {
	sample   func(context.Context) (Snapshot, error)
	publish  func(Snapshot)
	interval time.Duration
	grace    time.Duration

	mu sync.Mutex
	// watching holds each watcher by the channel that closes with its
	// connection.
	watching map[<-chan struct{}]chan struct{}
	// stop ends the sampling loop, and is nil while there is none.
	stop context.CancelFunc
	idle *time.Timer
}

func NewSampler(sample func(context.Context) (Snapshot, error), publish func(Snapshot), interval, grace time.Duration) *Sampler {
	return &Sampler{sample: sample, publish: publish, interval: interval, grace: grace, watching: map[<-chan struct{}]chan struct{}{}}
}

// Watch starts or stops the watching of the client whose connection closes
// done. A client counts once however often it asks, and stops when done
// closes, so one that leaves without saying so doesn't keep sampling going.
func (s *Sampler) Watch(done <-chan struct{}, on bool) {
	if !on {
		s.unwatch(done)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.watching[done] != nil {
		return
	}
	stopped := make(chan struct{})
	s.watching[done] = stopped
	go func() {
		select {
		case <-done:
			s.unwatch(done)
		case <-stopped:
		}
	}()
	if s.idle != nil {
		s.idle.Stop()
		s.idle = nil
	}
	if s.stop == nil {
		ctx, stop := context.WithCancel(context.Background())
		s.stop = stop
		go s.loop(ctx)
	}
}

func (s *Sampler) unwatch(done <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.watching[done] == nil {
		return
	}
	close(s.watching[done])
	delete(s.watching, done)
	if len(s.watching) == 0 {
		s.idle = time.AfterFunc(s.grace, s.halt)
	}
}

// halt stops the loop, unless a watcher arrived while the timer ran out.
func (s *Sampler) halt() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.watching) == 0 && s.stop != nil {
		s.stop()
		s.stop = nil
	}
}

func (s *Sampler) loop(ctx context.Context) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		// A failed sample is skipped: the next one may work.
		if snap, err := s.sample(ctx); err == nil && ctx.Err() == nil {
			s.publish(snap)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
