package server

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/literallyJoel/stack-orchestrator/internal/coreapi"
	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
)

// coreTools are the core's MCP tools. Each runs as a core API method
// (core-api.md, "Tools"), which takes the tool's arguments and returns its
// result, so plugins can call them too. The MCP server calls the same methods.
type coreTools struct {
	d   *Deps
	api *rpc.Server
	// started holds the jobs the tools started, which job_cancel may cancel.
	started sync.Map
}

// newCoreTools serves the tools' methods on api, the core API. A plugin needs
// the tools capability to call them, since they change what an agent can;
// agents' calls through the MCP server need none.
func newCoreTools(d *Deps, api *rpc.Server) *coreTools {
	t := &coreTools{d: d, api: api}
	handlers := t.handlers()
	for _, c := range coreapi.Tools() {
		run, ok := handlers[c.Method]
		if !ok {
			panic("no handler for the core tool " + c.Name)
		}
		api.Handle(c.Method, func(ctx context.Context, args map[string]any) (any, error) {
			if identity.CallerFrom(ctx).PluginID() != "" {
				if err := d.annotations.RequireCapability(ctx, "tools"); err != nil {
					return nil, err
				}
			}
			return run(ctx, args)
		})
	}
	return t
}

// call runs a tool's method through the core API, as a plugin's call would.
func (t *coreTools) call(ctx context.Context, method string, args map[string]any) (json.RawMessage, error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	return t.api.Call(ctx, method, []json.RawMessage{raw})
}

// handlers are the tools' implementations by core API method, the name each
// coreapi.Tools declaration gives.
func (t *coreTools) handlers() map[string]toolHandler {
	workspace := &WorkspaceService{d: t.d}
	overlays := &OverlayService{d: t.d}
	return map[string]toolHandler{
		"workspace.describe":       t.workspaceDescribe,
		"stacks.describe":          t.stackDescribe,
		"stacks.configGet":         t.stackConfigGet,
		"tags.get":                 t.tagsGet,
		"env.requirements":         t.envRequirements,
		"repos.dependencies":       t.repoDependencies,
		"overlays.examples":        t.overlayExamples,
		"repos.status":             t.repoStatus,
		"repos.branches":           withArgument("repo", workspace.RepoBranches),
		"repos.overview":           t.repoOverview,
		"repos.compare":            t.repoCompare,
		"repos.checkMerge":         t.repoCheckMerge,
		"repos.stashes":            t.repoStashes,
		"repos.commitPushed":       t.repoCommitPushed,
		"overlays.unpushed":        t.overlayUnpushed,
		"overlays.list":            withoutArguments(overlays.List),
		"overlays.preview":         withArgument("id", overlays.Preview),
		"overlays.changes":         t.overlayChanges,
		"stacks.status":            t.stackStatus,
		"checks.report":            t.checksReport,
		"jobs.list":                withoutArguments(func() ([]jobs.Info, error) { return t.d.Jobs.List(), nil }),
		"jobs.output":              withArgument("id", t.d.Jobs.Output),
		"jobs.wait":                t.jobWait,
		"repos.fetch":              withArgument("repo", t.agentJob(workspace.FetchRepo)),
		"repos.fetchAll":           t.repoFetchAll,
		"repos.fetchPullRequest":   t.repoFetchPullRequest,
		"repos.checkpoint":         withArgument("repo", t.agentJob(workspace.Checkpoint)),
		"tags.set":                 t.tagsSet,
		"repos.createBranch":       t.repoCreateBranch,
		"checks.run":               t.checksRun,
		"overlays.create":          t.overlayCreate,
		"overlays.setBranch":       t.overlaySetBranch,
		"jobs.cancel":              t.jobCancel,
		"messages.notify":          t.notify,
		"messages.requestReview":   t.requestReview,
		"messages.reportProgress":  t.reportProgress,
		"workspace.set":            t.workspaceSet,
		"stacks.select":            t.stackSelect,
		"stacks.configUpdate":      t.stackConfigUpdate,
		"checks.fix":               t.checksFix,
		"overlays.activate":        t.overlayActivate,
		"overlays.deactivate":      t.overlayDeactivate,
		"overlays.restorePrevious": t.overlayRestore,
		"overlays.startTemporary":  t.overlayStartTemporary,
		"overlays.endTemporary":    t.overlayEndTemporary,
		"stacks.up":                t.stackJob(stackUp),
		"stacks.down":              t.stackJob(stackDown),
		"stacks.build":             t.stackJob(stackBuild),
		"stacks.restart":           t.stackRestart,
		"repos.update":             t.repoUpdate,
		"repos.updateAll":          t.repoUpdateAll,
		"repos.push":               t.repoPush,
		"overlays.sync":            t.overlaySync,
		"repos.deleteBranches":     t.repoDeleteBranches,
		"repos.dropStashes":        t.repoDropStashes,
		"repos.pruneWorktrees":     t.repoPruneWorktrees,
	}
}

func argString(args map[string]any, key string) string {
	s, _ := args[key].(string)
	return strings.TrimSpace(s)
}

func argBool(args map[string]any, key string) bool {
	b, _ := args[key].(bool)
	return b
}

// argList reads a list argument into T. shape describes an item for the error.
func argList[T any](args map[string]any, key, shape string) ([]T, error) {
	var list []T
	raw, _ := json.Marshal(args[key])
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("%s must be a list of %s: %w", key, shape, err)
	}
	return list, nil
}

func requireArg(args map[string]any, key string) (string, error) {
	s := argString(args, key)
	if s == "" {
		return "", fmt.Errorf("%s is required", key)
	}
	return s, nil
}

func (t *coreTools) jobResult(info jobs.Info, err error) (any, error) {
	info, err = t.track(info, err)
	if err != nil {
		return nil, err
	}
	return map[string]any{"job": info, "next": "Call job_wait with id " + info.ID + " to wait for it to finish."}, nil
}

type toolHandler func(context.Context, map[string]any) (any, error)

func withArgument[T any](key string, fn func(string) (T, error)) toolHandler {
	return func(_ context.Context, args map[string]any) (any, error) {
		value, err := requireArg(args, key)
		if err != nil {
			return nil, err
		}
		return fn(value)
	}
}

func withoutArguments[T any](fn func() (T, error)) toolHandler {
	return func(context.Context, map[string]any) (any, error) { return fn() }
}

func (t *coreTools) agentJob(start func(string) (jobs.Info, error)) func(string) (any, error) {
	return func(id string) (any, error) { return t.jobResult(start(id)) }
}
