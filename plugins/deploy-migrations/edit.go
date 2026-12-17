package main

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/literallyJoel/stack-orchestrator/plugins/internal/stackstate"
)

// The methods below are what the plugin's UI calls to show and change a
// stack's migration. The generic settings form edits only top-level scalars,
// and the UI can call only plugin methods, so they stand in for settings.set.

// state is what the Migrations dialog shows for one stack: the services to
// pick from and the migration set now, nil when there is none.
type state struct {
	Services  []string   `json:"services"`
	Migration *migration `json:"migration"`
}

func (s *Service) Get(ctx context.Context, stack string) (state, error) {
	services, err := s.services(ctx, stack)
	if err != nil {
		return state{}, err
	}
	m, err := s.migration(ctx, stack)
	return state{Services: services, Migration: m}, err
}

// Set makes command, the program and its arguments, the stack's migration,
// run in service's image.
func (s *Service) Set(ctx context.Context, stack, service string, command []string) error {
	services, err := s.services(ctx, stack)
	if err != nil {
		return err
	}
	if err := validate(services, service, command); err != nil {
		return err
	}
	return s.update(ctx, stack, &migration{Service: service, Command: command})
}

func (s *Service) Clear(ctx context.Context, stack string) error {
	return s.update(ctx, stack, nil)
}

// validate checks what Set was given: the gate would otherwise never run the
// migration of a service the stack does not have, or fail on an empty command.
func validate(services []string, service string, command []string) error {
	if !slices.Contains(services, service) {
		return fmt.Errorf("the stack has no service %q", service)
	}
	if len(command) == 0 || command[0] == "" {
		return errors.New("the command needs a program to run")
	}
	return nil
}

func (s *Service) services(ctx context.Context, stack string) ([]string, error) {
	var described struct {
		Services []struct {
			Name string `json:"name"`
		} `json:"services"`
	}
	if err := s.p.Core.Call(ctx, "stacks.describe", &described, map[string]any{"stack": stack}); err != nil {
		return nil, err
	}
	names := make([]string, len(described.Services))
	for i, sv := range described.Services {
		names[i] = sv.Name
	}
	return names, nil
}

func (s *Service) load(ctx context.Context) (map[string]migration, error) {
	set := settings{Stacks: map[string]migration{}}
	if err := s.p.Settings(&set); err != nil {
		return nil, err
	}
	changed, err := stackstate.Upgrade(s.p.AppDir(), set.Stacks)
	if err == nil && changed {
		err = s.p.Core.SetSettings(ctx, map[string]any{"stacks": set.Stacks})
	}
	return set.Stacks, err
}

func (s *Service) migration(ctx context.Context, stack string) (*migration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key, err := stackstate.Current(s.p.AppDir(), stack)
	if err != nil {
		return nil, err
	}
	stacks, err := s.load(ctx)
	m, ok := stacks[key]
	if !ok || err != nil {
		return nil, err
	}
	return &m, nil
}

// settings.set replaces the entire plugin settings document.
func (s *Service) update(ctx context.Context, stack string, m *migration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key, err := stackstate.Current(s.p.AppDir(), stack)
	if err != nil {
		return err
	}
	stacks, err := s.load(ctx)
	if err != nil {
		return err
	}
	if m == nil {
		delete(stacks, key)
	} else {
		stacks[key] = *m
	}
	return s.p.Core.SetSettings(ctx, map[string]any{"stacks": stacks})
}
