package coreapi

import (
	"context"

	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
)

// Stacks are the operations on a stack that a plugin with the stacks
// capability may ask for: the server's own, as the user starts them.
type Stacks interface {
	// Checkout fetches the stack's repos and checks out ref in each, returning
	// the commit each repo is at, by repo.
	Checkout(ctx context.Context, stackID, ref string, log func(string)) (map[string]string, error)
	Build(ctx context.Context, stackID string, log func(string)) error
	// Up starts the stack as the user's Start does, with its swap strategies
	// and gates.
	Up(ctx context.Context, stackID string, log func(string)) error
	// Images returns the image, by ID, each service the stack builds runs now.
	Images(ctx context.Context, stackID string) (map[string]string, error)
	// TagImages gives each image, by service, the service's image name at tag,
	// or the name up runs when tag is "".
	TagImages(ctx context.Context, stackID string, images map[string]string, tag string, log func(string)) error
}

// StacksAPI serves the stacks capability's methods, which need the stacks capability. Each call that
// takes a job runs inside it.
type StacksAPI struct {
	api    *API
	stacks Stacks
}

// NewStacks returns the stacks API, which checks capabilities and writes into
// jobs with api.
func NewStacks(api *API, stacks Stacks) *StacksAPI {
	return &StacksAPI{api: api, stacks: stacks}
}

func (s *StacksAPI) Register(srv *rpc.Server) {
	srv.Handle("stacks.checkout", s.checkout)
	srv.Handle("stacks.buildInJob", s.build)
	srv.Handle("stacks.upInJob", s.up)
	srv.Handle("stacks.images", s.images)
	srv.Handle("stacks.tagImages", s.tagImages)
}

// inJob runs fn inside the job, once the caller is known to have the stacks
// capability.
func (s *StacksAPI) inJob(ctx context.Context, job string, fn func(ctx context.Context, log func(string)) error) error {
	if _, err := s.api.requireCapability(ctx, "stacks"); err != nil {
		return err
	}
	return s.api.runInJob(ctx, job, fn)
}

func (s *StacksAPI) checkout(ctx context.Context, stackID, ref, job string) (map[string]string, error) {
	var commits map[string]string
	err := s.inJob(ctx, job, func(ctx context.Context, log func(string)) (err error) {
		commits, err = s.stacks.Checkout(ctx, stackID, ref, log)
		return err
	})
	return commits, err
}

func (s *StacksAPI) build(ctx context.Context, stackID, job string) error {
	return s.inJob(ctx, job, func(ctx context.Context, log func(string)) error {
		return s.stacks.Build(ctx, stackID, log)
	})
}

func (s *StacksAPI) up(ctx context.Context, stackID, job string) error {
	return s.inJob(ctx, job, func(ctx context.Context, log func(string)) error {
		return s.stacks.Up(ctx, stackID, log)
	})
}

func (s *StacksAPI) images(ctx context.Context, stackID string) (map[string]string, error) {
	if _, err := s.api.requireCapability(ctx, "stacks"); err != nil {
		return nil, err
	}
	return s.stacks.Images(ctx, stackID)
}

func (s *StacksAPI) tagImages(ctx context.Context, stackID string, images map[string]string, tag, job string) error {
	return s.inJob(ctx, job, func(ctx context.Context, log func(string)) error {
		return s.stacks.TagImages(ctx, stackID, images, tag, log)
	})
}
