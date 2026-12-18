package coreapi_test

import (
	"encoding/json"
	"flag"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/literallyJoel/stack-orchestrator/internal/coreapi"
	"github.com/literallyJoel/stack-orchestrator/internal/gates"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/host"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/plugintest"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/protocol"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/literallyJoel/stack-orchestrator/internal/server"
	"github.com/literallyJoel/stack-orchestrator/internal/stats"
	"github.com/literallyJoel/stack-orchestrator/internal/strategy"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/logging"
	"github.com/onsi/ginkgo/v2"
)

var update = flag.Bool("update", false, "rewrite testdata/core-api.golden from the code")

const (
	goldenFile = "testdata/core-api.golden"
	specFile   = "../../docs/plugins/core-api.md"
)

// events are the events the core sends plugins, with the data each carries.
var events = map[string]any{
	protocol.CancelJobEvent: protocol.JobRef{},
	protocol.ForwardEvent: struct {
		Name string          `json:"name"`
		Data json.RawMessage `json:"data"`
	}{},
	protocol.SettingsChangedEvent:   map[string]any{},
	coreapi.AnnotationsChangedEvent: coreapi.AnnotationChange{},
	coreapi.OverlayCreatedEvent:     coreapi.OverlayCreated{},
	host.StateEvent:                 host.Status{},
	host.FeaturesEvent:              []host.Feature{},
	stats.SampleEvent:               stats.Snapshot{},
}

// calls are the calls the core makes to plugins that contribute its own
// points, with the argument and result of each, nil for null.
var calls = map[string][2]any{
	logging.EntriesMethod:    {logging.Request{}, []logging.Entry{}},
	gates.Point + ".Run":     {gates.Request{}, gates.Result{}},
	strategy.Point + ".Swap": {strategy.Request{}, nil},
}

// describeCoreAPI describes the methods, calls and events of the core API as
// the server serves them, in the rpc.DescribeType form.
func describeCoreAPI(t testing.TB) string {
	t.Helper()
	var b strings.Builder
	b.WriteString(server.New(t.TempDir(), nil).CoreAPI().Describe())
	// Tool handlers return any, hiding their result fields from Describe.
	b.WriteString("result repos.branches " + rpc.DescribeType(reflect.TypeFor[[]workspace.Branch]()) + "\n")
	b.WriteString("result repos.overview " + rpc.DescribeType(reflect.TypeFor[[]workspace.RepoOverview]()) + "\n")
	b.WriteString("result repos.status " + rpc.DescribeType(reflect.TypeFor[workspace.RepoStatus]()) + "\n")
	for _, name := range slices.Sorted(maps.Keys(calls)) {
		arg, result := calls[name][0], calls[name][1]
		b.WriteString("call " + name + "(" + rpc.DescribeType(reflect.TypeOf(arg)) + ")")
		if result != nil {
			b.WriteString(rpc.DescribeType(reflect.TypeOf(result)))
		}
		b.WriteString("\n")
	}
	for _, name := range slices.Sorted(maps.Keys(events)) {
		b.WriteString("event " + name + " " + rpc.DescribeType(reflect.TypeOf(events[name])) + "\n")
	}
	return b.String()
}

var _ = ginkgo.Describe("Core API", func() {
	// Changing the contract requires a new version in docs/plugins/core-api.md.
	ginkgo.It("matches the versioned golden file", ginkgo.Label("golden"), func() {
		t := ginkgo.GinkgoTB()
		plugintest.Golden(t, goldenFile, specFile, describeCoreAPI(t), *update)
	})
})
