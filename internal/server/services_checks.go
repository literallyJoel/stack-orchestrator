package server

import (
	"errors"
	"path/filepath"

	"github.com/literallyJoel/stack-orchestrator/internal/checks"
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
)

// SetChecks updates only the diagnostics, so they can be edited while Compose
// or the stack is unavailable.
func (s *StackService) SetChecks(id string, definitions []config.Check) error {
	return s.saveChecks(id, definitions, nil)
}

// EditChecks only replaces the definitions the editor originally opened.
func (s *StackService) EditChecks(id string, expected, definitions []config.Check) error {
	return s.saveChecks(id, definitions, &expected)
}

func (s *StackService) saveChecks(id string, definitions []config.Check, expected *[]config.Check) error {
	root, err := s.d.root()
	if err != nil {
		return err
	}
	_, err = s.d.setChecks(root, id, definitions, expected)
	return err
}

func (d *Deps) setChecks(root, id string, definitions []config.Check, expected *[]config.Check) (config.Stack, error) {
	if err := config.ValidateChecks(definitions); err != nil {
		return config.Stack{}, err
	}
	var stack config.Stack
	err := d.updateSettings(root, func(set *config.Settings) error {
		var err error
		stack, err = set.FindStack(id)
		if err != nil {
			return err
		}
		if expected != nil && !config.EqualChecks(stack.Checks, *expected) {
			return errors.New("Checks changed while you were editing. Copy any changes you want to keep, then close and reopen Configure checks.")
		}
		stack.Checks = definitions
		set.PutStack(stack)
		return nil
	})
	return stack, err
}

func (s *StackService) RunChecks(id string) (jobs.Info, error) {
	target, err := s.checkTarget(id)
	if err != nil {
		return jobs.Info{}, err
	}
	return s.d.Checks.Run(target)
}

func (s *StackService) CheckReport(id string) (checks.Report, error) {
	target, err := s.checkTarget(id)
	if err != nil {
		return checks.Report{}, err
	}
	return s.d.Checks.Report(target), nil
}

func (s *StackService) FixCheck(id, check, report, fix string) (jobs.Info, error) {
	target, err := s.checkTarget(id)
	if err != nil {
		return jobs.Info{}, err
	}
	return s.d.Checks.Fix(target, check, report, fix)
}

func (s *StackService) checkTarget(id string) (checks.Target, error) {
	root, set, err := s.d.settings()
	if err != nil {
		return checks.Target{}, err
	}
	stack, err := set.FindStack(id)
	if err != nil {
		return checks.Target{}, err
	}
	return checkTarget(root, stack)
}

func checkTarget(root string, stack config.Stack) (checks.Target, error) {
	if len(stack.ComposeFiles) == 0 {
		return checks.Target{}, errors.New("the stack has no Compose files")
	}
	return checks.Target{
		Workspace: root, Stack: stack.ID, Dir: filepath.Dir(stack.ComposeFiles[0]), Checks: stack.Checks,
	}, nil
}
