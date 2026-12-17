package server

import (
	"fmt"
	"slices"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/gates"
)

// GatePoint is the plugins' gates at one point, in the order they run.
type GatePoint struct {
	Point string       `json:"point"`
	Gates []gates.Gate `json:"gates"`
}

// Gates lists the running plugins' gates at each point that has any, in the
// order they run for the stack.
func (s *StackService) Gates(id string) ([]GatePoint, error) {
	_, set, err := s.d.settings()
	if err != nil {
		return nil, err
	}
	stack, err := set.FindStack(id)
	if err != nil {
		return nil, err
	}
	out := []GatePoint{}
	for _, point := range gates.Points {
		order, err := gates.Order(s.d.plugins, point, stack.GateOrder[point])
		if err != nil {
			return nil, err
		}
		if len(order) > 0 {
			out = append(out, GatePoint{point, order})
		}
	}
	return out, nil
}

// SetGateOrder sets the order of the gates at a point for the stack, by
// plugin ID. An empty order goes back to the order the plugins declare.
func (s *StackService) SetGateOrder(id, point string, plugins []string) error {
	if !slices.Contains(gates.Points, point) {
		return fmt.Errorf("%s is not a gate point", point)
	}
	return s.updateStack(id, func(stack *config.Stack) {
		if len(plugins) == 0 {
			delete(stack.GateOrder, point)
		} else {
			if stack.GateOrder == nil {
				stack.GateOrder = map[string][]string{}
			}
			stack.GateOrder[point] = plugins
		}
	})
}
