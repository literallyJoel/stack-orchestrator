package t3

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func describeThread(suite *testing.T) {
	ginkgo.Describe("T3 threads", func() {
		ginkgo.Context("recover from polling failures and report only completed replies", func() {
			for _, status := range []string{"completed", "failed", "interrupted", "cancelled"} {
				ginkgo.It(status, func() {
					synctest.Test(suite, func(t *testing.T) {
						defer ginkgo.GinkgoRecover()
						var lines []string
						log := func(line string) { lines = append(lines, line) }
						reads := 0
						thread, err := waitForThread(t.Context(), "thread-9", log, func() (Thread, error) {
							reads++
							switch reads {
							case 1:
								return Thread{}, errors.New("temporary disconnect")
							case 2, 3:
								return Thread{ID: "thread-9", Status: "running", WaitingForApproval: true}, nil
							case 4:
								return Thread{ID: "thread-9", Status: status, Reply: "Finished the task."}, nil
							default:
								ginkgo.Fail("kept polling a terminal thread")
								return Thread{}, nil
							}
						})
						Expect(err).NotTo(HaveOccurred())
						Expect(thread.Status).To(Equal(status))
						output := strings.Join(lines, "\n")
						Expect(strings.Count(output, "Waiting for an answer")).To(BeNumerically("==", 1))
						Expect(strings.Contains(output, "Finished the task.")).To(Equal((status == "completed")))
					})
				})
			}
		})

		ginkgo.It("retain their identity after disconnection", func() {
			synctest.Test(suite, func(t *testing.T) {
				defer ginkgo.GinkgoRecover()
				disconnected := errors.New("disconnected")
				thread, err := waitForThread(t.Context(), "thread-9", func(string) {}, func() (Thread, error) { return Thread{}, disconnected })
				Expect(thread.ID).To(Equal("thread-9"))
				Expect(thread.Done()).To(BeFalse())
				Expect(err).To(MatchError(disconnected))
			})
		})

		ginkgo.Context("distinguish a refused launch from an unknown outcome", func() {
			for _, tc := range []struct {
				name       string
				initialize bool
				unknown    bool
				reply      func(http.ResponseWriter, int)
			}{
				{"lost acknowledgment", true, true, func(w http.ResponseWriter, _ int) { panic(http.ErrAbortHandler) }},
				{"missing thread ID", true, true, func(w http.ResponseWriter, id int) {
					writeJSON(w, map[string]any{"id": id, "result": map[string]any{}})
				}},
				{"tool declined", true, false, func(w http.ResponseWriter, id int) {
					writeJSON(w, map[string]any{"id": id, "result": map[string]any{"isError": true, "content": []any{map[string]any{"type": "text", "text": "declined"}}}})
				}},
				{"initialization disconnected", false, false, nil},
			} {
				ginkgo.It(tc.name, func(ctx ginkgo.SpecContext) {
					requestIDs := make(chan string, 1)
					decodeErrors := make(chan error, 1)
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						var message struct {
							ID     int
							Method string
							Params struct {
								Arguments struct {
									ClientRequestID string `json:"clientRequestId"`
								}
							}
						}
						if err := json.NewDecoder(r.Body).Decode(&message); err != nil {
							decodeErrors <- err
							http.Error(w, err.Error(), http.StatusBadRequest)
							return
						}
						switch message.Method {
						case "initialize":
							if !tc.initialize {
								panic(http.ErrAbortHandler)
							}
							writeJSON(w, map[string]any{"id": message.ID, "result": map[string]any{"protocolVersion": protocolVersion}})
						case "notifications/initialized":
							w.WriteHeader(http.StatusAccepted)
						case "tools/call":
							requestIDs <- message.Params.Arguments.ClientRequestID
							tc.reply(w, message.ID)
						}
					}))
					defer server.Close()
					_, err := newMCPClient(server.URL, "token").launch(ctx, LaunchRequest{Scratch: true, Prompt: "work", Model: "m", ProviderInstanceID: "p"})
					Expect(decodeErrors).To(BeEmpty())
					Expect(err).To(HaveOccurred())
					Expect(errors.Is(err, ErrUnconfirmedLaunch)).To(Equal(tc.unknown))
					if tc.initialize {
						select {
						case id := <-requestIDs:
							if id == "" || (tc.unknown && !strings.Contains(err.Error(), id)) {
								ginkgo.Fail(fmt.Sprintf("request ID %q, error %v", id, err))
							}
						default:
							ginkgo.Fail("launch was not dispatched")
						}
					} else if len(requestIDs) != 0 {
						ginkgo.Fail("dispatched before initialization")
					}
				})
			}
		})
	})
}
