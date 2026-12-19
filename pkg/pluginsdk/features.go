package pluginsdk

import (
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/literallyJoel/stack-orchestrator/internal/plugin/protocol"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
)

const featuresEvent = protocol.FeaturesEvent

// ErrUnavailable is the error of a call that needs a plugin that is not
// available (protocol.md, "Errors", code 5). errors.Is matches any error with
// its code against it, including one another plugin's method returned.
var ErrUnavailable error = &rpc.Error{Code: rpc.CodeUnavailable, Message: "a plugin this needs is not available"}

type featureState = protocol.Feature

// Feature is one of the features the plugin's manifest declares, which works
// only while the plugins it needs run (manifest.md, "Features"). Server parts
// only: the core tells a plugin of its features as it becomes ready.
type Feature struct {
	p  *Plugin
	id string
}

func (p *Plugin) Feature(id string) Feature { return Feature{p: p, id: id} }

// Available reports whether every plugin the feature needs runs, at a version
// the manifest allows. It is false until the plugin is ready.
func (f Feature) Available() bool { return f.Err() == nil }

// Err returns nil while the feature is available. Otherwise it returns the
// error a method of the feature returns: ErrUnavailable's code, with the first
// plugin the feature is missing as data.plugin.
func (f Feature) Err() error {
	f.p.mu.Lock()
	state, ok := f.p.features[f.id]
	f.p.mu.Unlock()
	if ok && state.Available {
		return nil
	}
	if !ok || len(state.Missing) == 0 {
		return &rpc.Error{Code: rpc.CodeUnavailable, Message: f.id + " is not available"}
	}
	missing := state.Missing[0]
	data, _ := json.Marshal(map[string]string{"plugin": missing.Plugin})
	return &rpc.Error{Code: rpc.CodeUnavailable, Message: fmt.Sprintf("%s needs %s (%s)", state.Label, missing.Plugin, missing.Reason), Data: data}
}

// OnFeatureChange calls fn as the plugin becomes ready and each time one of
// its features changes availability or the reason it is unavailable.
func (p *Plugin) OnFeatureChange(fn func()) {
	p.OnEvent(featuresEvent, func(json.RawMessage) { fn() })
}

// setFeatures keeps the features the core sent. Callers hold p.mu.
func (p *Plugin) setFeatures(data json.RawMessage) {
	var list []featureState
	if err := json.Unmarshal(data, &list); err != nil {
		slog.Warn("The plugin's features could not be read", "err", err)
		return
	}
	p.features = make(map[string]featureState, len(list))
	for _, f := range list {
		p.features[f.ID] = f
	}
}
