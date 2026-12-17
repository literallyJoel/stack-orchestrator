package server

import (
	"context"
	"errors"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/compose"
	"github.com/literallyJoel/stack-orchestrator/internal/coreapi"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/stats"
)

const (
	statsInterval = 5 * time.Second
	statsGrace    = 30 * time.Second
)

// StatsService measures a stack's containers and the host.
type StatsService struct {
	d       *Deps
	sampler *stats.Sampler
	plugins *coreapi.StatsAPI
}

func newStatsService(d *Deps, api *coreapi.API) *StatsService {
	s := &StatsService{d: d}
	s.sampler = stats.NewSampler(func(ctx context.Context) (stats.Snapshot, error) { return s.Snapshot(ctx, "") },
		s.publish, statsInterval, statsGrace)
	s.plugins = coreapi.NewStats(api, s.Snapshot, s.sampler.Watch)
	return s
}

func (s *StatsService) publish(snap stats.Snapshot) {
	s.d.emit(stats.SampleEvent, snap)
	s.plugins.Publish(snap)
}

// Snapshot measures the stack's containers, which are none unless it runs, and
// the host. An empty stackID means the active stack.
func (s *StatsService) Snapshot(ctx context.Context, stackID string) (stats.Snapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	root, set, stack, err := s.d.stackOrActive(stackID)
	if errors.Is(err, errNoActiveStack) {
		host, err := stats.HostUsage(ctx, root)
		return stats.Snapshot{Time: time.Now(), Containers: []stats.Container{}, Host: host}, err
	}
	if err != nil {
		return stats.Snapshot{}, err
	}
	r, err := stackRuntime(root, set, stack)
	if err != nil {
		return stats.Snapshot{}, err
	}
	project, err := r.prepare(ctx)
	if err != nil {
		return stats.Snapshot{}, err
	}
	containers, err := compose.Status(ctx, project)
	if err != nil {
		return stats.Snapshot{}, err
	}
	usage, err := stats.ContainerUsage(ctx, project, containers)
	if err != nil {
		return stats.Snapshot{}, err
	}
	host, err := stats.HostUsage(ctx, root)
	return stats.Snapshot{Time: time.Now(), StackID: stack.ID, Containers: usage, Host: host}, err
}

// PruneDocker removes, as a job, what Docker keeps that nothing uses, which
// is what DiskUsage counts as reclaimable: stopped containers, unused
// networks, images no container uses and unused build cache. With volumes it
// also removes anonymous volumes no container uses; named volumes are always
// kept. Then it measures Docker's disk use again. It changes the host, so
// only admins may call it.
func (s *StatsService) PruneDocker(volumes bool) jobs.Info {
	args := []string{"system", "prune", "--all", "--force"}
	if volumes {
		args = append(args, "--volumes")
	}
	prune := jobs.Command("", nil, "docker", args...)
	return s.d.Jobs.Start("clean up Docker", func(ctx context.Context, log func(string)) error {
		err := prune(ctx, log)
		// Even a prune that failed may have removed some of it.
		s.d.monitor.measureDisk(ctx)
		return err
	})
}

// Watch starts or stops the calling app's watching, which also ends with its
// connection. While anything watches, the apps and the plugins watching receive
// "stats.sample" every few seconds, for the active stack.
func (s *StatsService) Watch(ctx context.Context, on bool) { s.sampler.Watch(connDone(ctx), on) }
