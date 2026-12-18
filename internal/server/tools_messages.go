package server

import (
	"context"
)

func (t *coreTools) notify(_ context.Context, args map[string]any) (any, error) {
	msg, err := requireArg(args, "message")
	if err != nil {
		return nil, err
	}
	tone := Tone(argString(args, "tone"))
	if tone != ToneSuccess && tone != ToneError {
		tone = ToneInfo
	}
	t.d.Emit(NotifyEvent, Notice{Message: msg, Tone: tone})
	return map[string]any{"shown": true}, nil
}

func (t *coreTools) requestReview(_ context.Context, args map[string]any) (any, error) {
	overlay, err := requireArg(args, "overlay")
	if err != nil {
		return nil, err
	}
	summary, err := requireArg(args, "summary")
	if err != nil {
		return nil, err
	}
	t.d.Emit(ReviewEvent, ReviewRequest{Overlay: overlay, Summary: summary})
	return map[string]any{"requested": true}, nil
}

func (t *coreTools) reportProgress(_ context.Context, args map[string]any) (any, error) {
	target, err := requireArg(args, "target")
	if err != nil {
		return nil, err
	}
	msg, err := requireArg(args, "message")
	if err != nil {
		return nil, err
	}
	t.d.record("report_progress", target+": "+msg)
	return map[string]any{"recorded": true}, nil
}
