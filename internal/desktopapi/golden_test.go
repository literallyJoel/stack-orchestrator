package desktopapi_test

import (
	"flag"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/internal/desktopapi"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/plugintest"
	"github.com/literallyJoel/stack-orchestrator/internal/plugin/protocol"
	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/onsi/ginkgo/v2"
)

var update = flag.Bool("update", false, "rewrite testdata/desktop-api.golden from the code")

// events are the events the app sends desktop parts, with the data each carries.
var events = map[string]any{
	protocol.SettingsChangedEvent:      map[string]any{},
	desktopapi.NotificationActionEvent: desktopapi.ActionChosen{},
	desktopapi.MenuClickedEvent:        desktopapi.MenuClick{},
}

// transportCalls are the calls the app makes to a transport, as a desktop
// part serving them would declare them; settings are the saved server's.
func transportCalls() *rpc.Server {
	type settings = map[string]any
	calls := rpc.NewServer(nil)
	calls.Handle("core.transport.Connect", (func(settings, bool) (desktopapi.Connection, error))(nil))
	calls.Handle("core.transport.Run", (func(settings, string, []byte) (desktopapi.RunResult, error))(nil))
	calls.Handle("core.transport.TerminalCommand", (func(settings, string) ([]string, error))(nil))
	calls.Handle("core.transport.EditorAddress", (func(settings, string) (*string, error))(nil))
	calls.Handle("core.transport.IsLocal", (func(settings) (bool, error))(nil))
	return calls
}

var _ = ginkgo.Describe("Desktop API", func() {

	ginkgo.It("matches the versioned golden file", ginkgo.Label("golden"), func() {
		t := ginkgo.GinkgoTB()
		srv := rpc.NewServer(nil)
		desktopapi.New(nil, nil, nil).Register(srv)
		var b strings.Builder
		b.WriteString(srv.Describe())
		for line := range strings.Lines(transportCalls().Describe()) {
			b.WriteString("call " + line)
		}
		for _, name := range slices.Sorted(maps.Keys(events)) {
			b.WriteString("event " + name + " " + rpc.DescribeType(reflect.TypeOf(events[name])) + "\n")
		}
		plugintest.Golden(t, "testdata/desktop-api.golden", "../../docs/plugins/desktop-api.md", b.String(), *update)
	})
})
