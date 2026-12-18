package pluginsdk

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/literallyJoel/stack-orchestrator/internal/rpc"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("SDK feature availability", func() {
	ginkgo.It("tracks events from the core", func() {
		p := New("git", "0.1.0")
		assist := p.Feature("agentAssist")
		Expect(assist.Available()).To(BeFalse(), "a feature is available before the core said so")
		changes := 0
		p.OnFeatureChange(func() { changes++ })

		p.onEvent(featuresEvent, json.RawMessage(`[{"id": "agentAssist", "label": "Help from agents", "available": false,
		"missing": [{"plugin": "agents", "reason": "stopped"}]}]`))
		err := assist.Err()
		var data struct {
			Plugin string `json:"plugin"`
		}
		if rpcErr, ok := errors.AsType[*rpc.Error](err); !ok || json.Unmarshal(rpcErr.Data, &data) != nil || data.Plugin != "agents" {
			ginkgo.Fail(fmt.Sprintf("err = %#v, want the missing plugin named", err))
		}
		Expect(err).To(MatchError(ErrUnavailable))

		p.onEvent(featuresEvent, json.RawMessage(`[{"id": "agentAssist", "label": "Help from agents", "available": true, "missing": []}]`))
		Expect(assist.Available()).To(BeTrue())
		Expect(changes).To(BeNumerically("==", 2))
	})

	// A plugin tells the unavailable error from another plugin's method by its
	// code, as it arrives over the stream.
	ginkgo.It("recognises unavailability errors from another plugin", func() {
		forwarded := &rpc.Error{Code: rpc.CodeUnavailable, Message: "agents is not running", Data: json.RawMessage(`{"plugin":"agents"}`)}
		Expect(forwarded).To(MatchError(ErrUnavailable), "an unavailable error from another plugin does not match")
		Expect(&rpc.Error{Code: rpc.CodeNotRunning}).NotTo(MatchError(ErrUnavailable), "another code matches")
	})
})
