package server

import "github.com/literallyJoel/stack-orchestrator/internal/jobs"

type JobService struct{ d *Deps }

// List returns jobs, newest first.
func (s *JobService) List() []jobs.Info { return s.d.Jobs.List() }

func (s *JobService) Output(id string) ([]string, error) { return s.d.Jobs.Output(id) }

func (s *JobService) Cancel(id string) error { return s.d.Jobs.Cancel(id) }
