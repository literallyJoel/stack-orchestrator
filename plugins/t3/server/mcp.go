package main

import (
	"context"
	"errors"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk"
	"github.com/literallyJoel/stack-orchestrator/plugins/t3/internal/t3"
)

// threadAnnotation is the annotation an overlay's thread is kept in.
const threadAnnotation = "t3.thread"

// linkThreadInput is the input of the t3.link_thread tool.
type linkThreadInput struct {
	OverlayID  string `json:"overlayId"`
	ThreadLink string `json:"threadLink"`
}

// linkThread is the t3.link_thread tool: it saves the thread an agent runs in on
// the overlay, so the overlay offers to open it.
func (s *Service) linkThread(ctx context.Context, in linkThreadInput) (string, error) {
	ref, ok := t3.ParseThreadLink(in.ThreadLink)
	if !ok {
		return "", errors.New("threadLink must be a thread link such as t3-thread://v2/<environment>/<thread>")
	}
	// Without a sign-in the thread could not be opened, so it is not saved.
	if _, _, err := s.signedIn(ctx); err != nil {
		return "", errors.New("the thread was not saved because Stack Orchestrator is not connected to T3 Code")
	}
	if err := s.p.Core.SetAnnotation(ctx, pluginsdk.Overlay(in.OverlayID), threadAnnotation, ref); err != nil {
		return "", err
	}
	return "linked", nil
}
