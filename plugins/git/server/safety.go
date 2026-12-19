package main

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// gateRequest and gateResult are core.gate.Run's argument and result
// (core-api.md, "Gates").
type gateRequest struct {
	Point string `json:"point"`
}

type gateResult struct {
	Outcome string `json:"outcome"`
	Reason  string `json:"reason,omitempty"`
}

// leaveOverlay is the action the user is asked about when leaving an overlay
// that has unpushed commits.
const leaveOverlay = "git.leave_overlay"

// gate is the plugin's gate at overlay.beforeActivate: it runs before the stack
// leaves the overlay it runs now, for another overlay or the main checkouts.
// When that overlay has commits on no branch of origin, it asks the user, and
// refuses unless they confirm. The overlay being switched to is not known to
// a gate, so it also asks when an overlay is activated again.
func (s *Service) gate(ctx context.Context, _ gateRequest) (gateResult, error) {
	var overlays []overlayInfo
	if err := s.core.Call(ctx, "overlays.list", &overlays, map[string]any{}); err != nil {
		return gateResult{}, err
	}
	i := slices.IndexFunc(overlays, func(o overlayInfo) bool { return o.Active })
	if i < 0 {
		return gateResult{Outcome: "allowed"}, nil
	}
	unpushed, err := s.Unpushed(ctx, overlays[i].ID)
	if err != nil {
		return gateResult{}, err
	}
	var where []string
	for _, r := range unpushed {
		if r.Unpushed > 0 {
			where = append(where, fmt.Sprintf("%s (%d)", r.Repo, r.Unpushed))
		}
	}
	if len(where) == 0 {
		return gateResult{Outcome: "allowed"}, nil
	}
	summary := fmt.Sprintf("Overlay %s has commits that are not on origin in %s. Leave it anyway?", overlays[i].ID, strings.Join(where, ", "))
	var confirmed bool
	if err := s.core.Call(ctx, "approvals.request", &confirmed, leaveOverlay, "interrupting", summary); err != nil {
		return gateResult{}, err
	}
	if !confirmed {
		return gateResult{Outcome: "refused", Reason: fmt.Sprintf("overlay %s has commits that are not on origin (%s), and leaving it was not confirmed", overlays[i].ID, strings.Join(where, ", "))}, nil
	}
	return gateResult{Outcome: "allowed"}, nil
}

// stepRequest is deploy.step.Run's argument (the deploy plugin's
// docs/deploy-step.md), of which the check reads the stage, the stack, the job
// and the commit each repo is at.
type stepRequest struct {
	Stage   string `json:"stage"`
	Rollout struct {
		Stack   string            `json:"stack"`
		Job     string            `json:"job"`
		Commits map[string]string `json:"commits"`
	} `json:"rollout"`
}

// deployStep is the plugin's step in the deploy plugin's rollouts. Before the
// build it refuses the rollout when a repo is at a commit that no branch of
// origin has, which no one else could fetch, unless the stack is one the
// settings allow it for.
func (s *Service) deployStep(ctx context.Context, req stepRequest) error {
	if req.Stage != "beforeBuild" {
		return nil
	}
	set, err := s.settings()
	if err != nil {
		return err
	}
	log := func(line string) { _ = s.core.Call(ctx, "jobs.log", nil, req.Rollout.Job, line) }
	if slices.Contains(set.AllowUnpushedDeploys, req.Rollout.Stack) {
		log("git: not checking that the commits are on origin, as the Git plugin's settings say for " + req.Rollout.Stack)
		return nil
	}
	var missing []string
	for _, repo := range slices.Sorted(maps.Keys(req.Rollout.Commits)) {
		commit := req.Rollout.Commits[repo]
		pushed, err := s.commitPushed(ctx, repo, commit)
		if err != nil {
			return fmt.Errorf("could not check that %s's commit is on origin: %w", repo, err)
		}
		if !pushed {
			missing = append(missing, fmt.Sprintf("%s %.7s", repo, commit))
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("commits that are not on origin cannot be deployed: %s. Push them, or allow this for %s in the Git plugin's settings", strings.Join(missing, ", "), req.Rollout.Stack)
	}
	log("git: every commit is on origin")
	return nil
}
