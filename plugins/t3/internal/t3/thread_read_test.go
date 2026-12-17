package t3

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// threadServer answers t3_thread_read with a fixed thread, as the activity view
// returns it.
func threadServer(t testing.TB, status string, pending int, items []map[string]any) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     *int   `json:"id"`
			Method string `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.ID == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var result any = map[string]any{"protocolVersion": protocolVersion}
		if req.Method == "tools/call" {
			result = map[string]any{"structuredContent": map[string]any{
				"thread": map[string]any{"threadId": "thread-1", "status": status, "pendingRequestCount": pending},
				"items":  items,
			}}
		}
		writeJSON(w, map[string]any{"jsonrpc": "2.0", "id": *req.ID, "result": result})
	}))
	t.Cleanup(srv.Close)
	return newMCPClient(srv.URL, "token")
}

var _ = ginkgo.Describe("Thread state", func() {
	ginkgo.It("identifies pending approval", func() {
		t := ginkgo.GinkgoTB()
		c := threadServer(t, "running", 1, []map[string]any{{"type": "user_message", "text": "Merge."}})
		th, err := c.readThread(context.Background(), "thread-1")
		Expect(err).NotTo(HaveOccurred())
		Expect(th.WaitingForApproval).To(BeTrue())
		Expect(th.Done()).To(BeFalse())
	})

	ginkgo.It("extracts the reply", func() {
		t := ginkgo.GinkgoTB()
		c := threadServer(t, "completed", 0, []map[string]any{
			{"type": "assistant_message", "text": "Committed in two commits."},
		})
		th, err := c.readThread(context.Background(), "thread-1")
		Expect(err).NotTo(HaveOccurred())
		Expect(th.Reply).To(Equal("Committed in two commits."))
	})
})
