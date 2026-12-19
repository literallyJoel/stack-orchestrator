package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk"
)

// overlayCreated is the core's event for a new overlay, which carries who
// created it (core-api.md, "Events to plugins").
const overlayCreated = "overlay.created"

// createdByKey is the annotation that names the agent that created an overlay.
const createdByKey = "agents.createdBy"

// agentCaller is the prefix the core gives an agent's calls (core-api.md,
// "Caller").
const agentCaller = "agent:"

// recordCreator names the agent that created an overlay, when the event says
// an agent created it. Overlays the app creates get no annotation.
func recordCreator(p *pluginsdk.Plugin, data json.RawMessage) {
	var created struct {
		ID     string `json:"id"`
		Caller string `json:"caller"`
	}
	if err := json.Unmarshal(data, &created); err != nil {
		slog.Warn("An overlay's creation could not be read", "err", err)
		return
	}
	agent, ok := strings.CutPrefix(created.Caller, agentCaller)
	if !ok {
		return
	}
	if err := p.Core.SetAnnotation(context.Background(), pluginsdk.Overlay(created.ID), createdByKey, agent); err != nil {
		slog.Warn("An overlay's creator could not be saved", "overlay", created.ID, "err", err)
	}
}
