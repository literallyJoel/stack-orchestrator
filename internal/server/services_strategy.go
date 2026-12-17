package server

import (
	"fmt"
	"slices"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/compose"
	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/strategy"
)

// StackStrategies are the swap strategies of a stack's services.
type StackStrategies struct {
	// Fallback is whether a service whose strategy cannot run is recreated
	// without asking.
	Fallback bool              `json:"fallback"`
	Services []ServiceStrategy `json:"services"`
}

type ServiceStrategy struct {
	Service string `json:"service"`
	// Plugin is the plugin of the picked strategy, or "" for recreate.
	Plugin string `json:"plugin"`
	// Unavailable says why the picked strategy cannot run, when it cannot.
	Unavailable string            `json:"unavailable,omitempty"`
	Choices     []strategy.Choice `json:"choices"`
}

// Strategies lists the stack's services with the strategy picked for each and
// the running plugins' strategies the user could pick, with what the service
// lacks for each.
func (s *StackService) Strategies(id string) (StackStrategies, error) {
	r, services, err := s.composeServices(id)
	if err != nil {
		return StackStrategies{}, err
	}
	unavailable, err := strategy.Unavailable(s.d.plugins, r.stack)
	if err != nil {
		return StackStrategies{}, err
	}
	out := StackStrategies{Fallback: r.stack.StrategyFallback, Services: []ServiceStrategy{}}
	for _, sv := range services {
		choices, err := strategy.Choices(s.d.plugins, sv)
		if err != nil {
			return StackStrategies{}, err
		}
		out.Services = append(out.Services, ServiceStrategy{sv.Name, r.stack.Strategies[sv.Name], unavailable[sv.Name], choices})
	}
	return out, nil
}

// UnavailableStrategies says, for each service whose picked strategy cannot
// run, why, so the app can ask before Up whether to recreate it instead.
// It is empty when the stack falls back to recreate without asking.
func (s *StackService) UnavailableStrategies(id string) (map[string]string, error) {
	_, set, err := s.d.settings()
	if err != nil {
		return nil, err
	}
	stack, err := set.FindStack(id)
	if err != nil || stack.StrategyFallback {
		return map[string]string{}, err
	}
	return strategy.Unavailable(s.d.plugins, stack)
}

// SetStrategy picks the plugin whose swap strategy replaces the service's
// containers, which must offer it for the service. An empty plugin goes back
// to recreate.
func (s *StackService) SetStrategy(id, service, plugin string) error {
	if plugin != "" {
		_, services, err := s.composeServices(id)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(services, func(sv compose.Service) bool { return sv.Name == service })
		if i < 0 {
			return fmt.Errorf("the stack has no service %s", service)
		}
		choices, err := strategy.Choices(s.d.plugins, services[i])
		if err != nil {
			return err
		}
		j := slices.IndexFunc(choices, func(c strategy.Choice) bool { return c.Plugin == plugin })
		switch {
		case j < 0:
			return fmt.Errorf("%s has no swap strategy running", plugin)
		case len(choices[j].Missing) > 0:
			return fmt.Errorf("%s needs %s on %s", choices[j].Name, strings.Join(choices[j].Missing, " and "), service)
		}
	}
	return s.updateStack(id, func(stack *config.Stack) {
		if plugin == "" {
			delete(stack.Strategies, service)
			return
		}
		if stack.Strategies == nil {
			stack.Strategies = map[string]string{}
		}
		stack.Strategies[service] = plugin
	})
}

// SetStrategyFallback sets whether a service whose strategy cannot run is
// recreated without asking.
func (s *StackService) SetStrategyFallback(id string, on bool) error {
	return s.updateStack(id, func(stack *config.Stack) { stack.StrategyFallback = on })
}

// composeServices returns the stack and its services as compose resolves them now.
func (s *StackService) composeServices(id string) (running, []compose.Service, error) {
	r, err := s.d.running(id)
	if err != nil {
		return running{}, nil, err
	}
	ctx, cancel := requestContext()
	defer cancel()
	project, err := r.prepare(ctx)
	if err != nil {
		return running{}, nil, err
	}
	services, err := compose.Services(ctx, project)
	return r, services, err
}
