package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/plugins/t3/internal/t3"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("T3 handoff", func() {
	ginkgo.Context("determines whether a backup may follow a thread outcome", func() {
		for _, tc := range []struct {
			name    string
			thread  t3.Thread
			err     error
			outcome string
		}{
			{"launch refused", t3.Thread{}, errors.New("launch refused"), "failed"},
			{"confirmed failure", t3.Thread{ID: "thread-1", Status: "failed"}, nil, "failed"},
			{"completed", t3.Thread{ID: "thread-1", Status: "completed"}, nil, "finished"},
			{"unacknowledged launch", t3.Thread{}, t3.ErrUnconfirmedLaunch, "unconfirmed"},
			{"lost contact after launch", t3.Thread{ID: "thread-1"}, errors.New("disconnected"), "unconfirmed"},
			{"interrupted by the user", t3.Thread{ID: "thread-1", Status: "interrupted"}, nil, "stopped"},
		} {
			ginkgo.It(tc.name, func() {
				got := threadOutcome(tc.thread, tc.err)
				Expect(got.Outcome).To(Equal(tc.outcome))
				if tc.outcome == "unconfirmed" && tc.thread.ID != "" && !strings.Contains(got.Error, tc.thread.ID) {
					ginkgo.Fail(fmt.Sprintf("a thread that may still run is not named: %q", got.Error))
				}
			})
		}
	})
})
