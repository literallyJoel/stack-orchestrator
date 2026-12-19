package main

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
)

// fakeCore plays the core API for the service: each method answers with what
// its handler returns, and every call is kept to look at.
type fakeCore struct {
	handlers map[string]func(args []any) (any, error)

	mu    sync.Mutex
	calls []coreCall
}

type coreCall struct {
	method string
	args   []any
}

// reply is a handler that always answers v.
func reply(v any) func([]any) (any, error) {
	return func([]any) (any, error) { return v, nil }
}

// object is the arguments of a call to a core method, which take one object.
func object(args []any) map[string]any {
	if len(args) == 1 {
		if obj, ok := args[0].(map[string]any); ok {
			return obj
		}
	}
	return nil
}

func (f *fakeCore) Call(_ context.Context, method string, result any, args ...any) error {
	f.mu.Lock()
	f.calls = append(f.calls, coreCall{method, args})
	f.mu.Unlock()
	handler, ok := f.handlers[method]
	if !ok {
		return fmt.Errorf("the test did not expect a call to %s", method)
	}
	answer, err := handler(args)
	if err != nil || result == nil {
		return err
	}
	data, err := json.Marshal(answer)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, result)
}

// called returns the arguments of each call to method, in order.
func (f *fakeCore) called(method string) [][]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out [][]any
	for _, c := range f.calls {
		if c.method == method {
			out = append(out, c.args)
		}
	}
	return out
}
