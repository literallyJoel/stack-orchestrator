package t3

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/manifest"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

type fakeT3 struct {
	sessions      atomic.Int32
	clientVersion atomic.Value
	srv           *httptest.Server
	sse           bool
	challenge     string
}

func newFakeT3(t testing.TB, sse bool) *fakeT3 {
	f := &fakeT3{sse: sse}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/oauth-protected-resource", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"authorization_servers": []string{f.srv.URL}})
	})
	mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"authorization_endpoint": f.srv.URL + "/oauth/mcp/authorize",
			"token_endpoint":         f.srv.URL + "/oauth/mcp/token",
			"registration_endpoint":  f.srv.URL + "/oauth/mcp/register",
		})
	})
	mux.HandleFunc("/oauth/mcp/register", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			RedirectURIs []string `json:"redirect_uris"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if len(body.RedirectURIs) != 1 {
			http.Error(w, "bad redirect", http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusCreated)
		writeJSON(w, map[string]any{"client_id": "client-123"})
	})
	mux.HandleFunc("/oauth/mcp/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Method != http.MethodPost || r.Header.Get("Authorization") != "" ||
			r.PostForm.Get("grant_type") != "authorization_code" || r.PostForm.Get("client_id") != "client-123" ||
			r.PostForm.Has("client_secret") || r.PostForm.Get("resource") != f.srv.URL+"/mcp" ||
			!strings.HasPrefix(r.PostForm.Get("redirect_uri"), "http://127.0.0.1:") || r.PostForm.Get("code") != "good-code" {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if base64.RawURLEncoding.EncodeToString(sum[:]) != f.challenge {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		writeJSON(w, map[string]any{"access_token": "token-abc", "expires_in": 3600, "scope": "orchestration:read orchestration:operate"})
	})
	mux.HandleFunc("/mcp", f.handleMCP)
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeT3) handleMCP(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID     *int            `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.ID == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	if r.Header.Get("Authorization") != "Bearer token-abc" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	var result any
	switch req.Method {
	case "initialize":
		var params struct {
			ClientInfo struct{ Version string }
		}
		_ = json.Unmarshal(req.Params, &params)
		f.clientVersion.Store(params.ClientInfo.Version)
		f.sessions.Add(1)
		w.Header().Set("Mcp-Session-Id", "session")
		result = map[string]any{"protocolVersion": protocolVersion}
	case "tools/call":
		if r.Header.Get("Mcp-Session-Id") != "session" {
			http.Error(w, "missing session", http.StatusBadRequest)
			return
		}
		var p struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(req.Params, &p)
		switch p.Name {
		case "orchestrator_capabilities":
			result = map[string]any{"structuredContent": map[string]any{"runtimeMode": "approval-required"}}
		case "t3_project_list":
			result = map[string]any{
				"content": []any{map[string]any{"type": "text", "text": "{}"}},
				"structuredContent": map[string]any{"projects": []any{
					map[string]any{"id": "p1", "title": "Live", "workspaceRoot": "/a", "archivedAt": nil, "deletedAt": nil},
					map[string]any{"id": "p2", "title": "Old", "workspaceRoot": "/b", "archivedAt": "2026-01-01", "deletedAt": nil},
				}},
			}
		default:
			result = map[string]any{"content": []any{map[string]any{"type": "text", "text": "unknown tool " + p.Name}}, "isError": true}
		}
	default:
		writeRPCError(w, *req.ID, "method not found")
		return
	}
	if f.sse {
		w.Header().Set("Content-Type", "text/event-stream")
		msg, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": *req.ID, "result": result})
		_, _ = fmt.Fprintf(w, "event: message\ndata: %s\n\n", msg)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	writeJSON(w, map[string]any{"jsonrpc": "2.0", "id": *req.ID, "result": result})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func writeRPCError(w http.ResponseWriter, id int, msg string) {
	writeJSON(w, map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": -32601, "message": msg}})
}

func visitCallback(t testing.TB, auth, response url.Values) string {
	t.Helper()
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(auth.Get("redirect_uri") + "?" + response.Encode())
	Expect(err).NotTo(HaveOccurred())
	defer resp.Body.Close()
	page, err := io.ReadAll(resp.Body)
	Expect(err).NotTo(HaveOccurred())
	return string(page)
}

// memorySecrets stands in for the plugin's secrets in the core.
type memorySecrets map[string]string

func (m memorySecrets) GetSecret(_ context.Context, name string) (string, error) { return m[name], nil }
func (m memorySecrets) DeleteSecret(_ context.Context, name string) error {
	delete(m, name)
	return nil
}
func (m memorySecrets) SetSecret(_ context.Context, name, value string) error {
	m[name] = value
	return nil
}

var _ = ginkgo.Describe("T3 client", func() {
	ginkgo.Context("reads projects and capabilities in one session", func() {
		for _, sse := range []bool{false, true} {
			ginkgo.It(fmt.Sprintf("sse=%v", sse), func(ctx ginkgo.SpecContext) {
				t := ginkgo.GinkgoTB()
				f := newFakeT3(t, sse)
				c := Credentials{BaseURL: f.srv.URL, Token: token{AccessToken: "token-abc"}}.Client(nil)
				projects, err := c.Projects(ctx)
				Expect(err).NotTo(HaveOccurred())
				Expect(projects).To(HaveLen(1))
				Expect(projects[0].ID).To(Equal("p1"))
				caps, err := c.Capabilities(ctx)
				Expect(err).NotTo(HaveOccurred())
				Expect(caps.Ceiling).To(Equal("approval-required"))
				Expect(caps.HandoffProblem).To(ContainSubstring("No models"))
				Expect(f.sessions.Load()).To(BeNumerically("==", 1))
				m, err := manifest.Load("../..")
				Expect(err).NotTo(HaveOccurred())
				Expect(f.clientVersion.Load()).To(Equal(m.Version))
			})
		}
	})

	ginkgo.It("requests sign-in when credentials are rejected", func() {
		t := ginkgo.GinkgoTB()
		f := newFakeT3(t, false)
		c := newMCPClient(f.srv.URL, "wrong")
		err := c.callTool(context.Background(), "t3_project_list", map[string]any{}, nil)
		Expect(err).To(MatchError(ErrSignInNeeded))
	})

	ginkgo.It("surfaces tool errors", func() {
		t := ginkgo.GinkgoTB()
		f := newFakeT3(t, false)
		c := newMCPClient(f.srv.URL, "token-abc")
		err := c.callTool(context.Background(), "nope", map[string]any{}, nil)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("unknown tool nope"))
	})

	ginkgo.It("completes the OAuth round trip", func() {
		t := ginkgo.GinkgoTB()
		f := newFakeT3(t, false)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()

		creds, err := Login(ctx, f.srv.URL, LoginOptions{
			Open: func(authURL string) error {
				u, err := url.Parse(authURL)
				if err != nil {
					return err
				}
				q := u.Query()
				if q.Get("code_challenge_method") != "S256" || q.Get("resource") != f.srv.URL+"/mcp" ||
					q.Get("state") == "" || q.Get("scope") != "orchestration:read orchestration:operate" ||
					q.Get("response_type") != "code" || q.Get("client_id") != "client-123" {
					return fmt.Errorf("unexpected authorise parameters: %v", q)
				}
				f.challenge = q.Get("code_challenge")
				page := visitCallback(t, q, url.Values{"code": {"good-code"}, "state": {q.Get("state")}})
				Expect(page).To(ContainSubstring("T3 Code approved access"))
				return nil
			},
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(creds.Token.AccessToken).To(Equal("token-abc"))
		Expect(creds.ClientID).To(Equal("client-123"))
		Expect(creds.Token.Scope).To(Equal("orchestration:read orchestration:operate"))
		Expect(creds.Token.ExpiresAt.IsZero()).To(BeFalse())
		Expect(creds.Expired(time.Now())).To(BeFalse())
	})

	ginkgo.It("accepts plain text JSON and redacts exchange failures", func(ctx ginkgo.SpecContext) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.FormValue("code") == "declined" {
				http.Error(w, "private response", http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "text/plain")
			_, _ = io.WriteString(w, `{"access_token":"fixture"}`)
		}))
		defer srv.Close()
		request := func(code string) (token, error) {
			return exchange(ctx, srv.Client(), metadata{TokenEndpoint: srv.URL}, "client", "redirect", code, "verifier", "resource")
		}
		tok, err := request("success")
		Expect(err).NotTo(HaveOccurred())
		Expect(tok.AccessToken).To(Equal("fixture"))
		Expect(tok.ExpiresAt.IsZero()).To(BeFalse())
		Expect(tok.ExpiresAt.After(time.Now())).To(BeFalse())
		if _, err := request("declined"); err == nil || strings.Contains(err.Error(), "private response") || !strings.Contains(err.Error(), "401") {
			ginkgo.Fail(fmt.Sprintf("unexpected sign-in error %v", err))
		}
	})

	ginkgo.Context("reports approval failures in the app and browser", func() {
		for _, tc := range []struct {
			name, code, rejection, appError, browserMessage string
		}{
			{"denied", "", "access_denied", "access_denied", "Sign-in declined"},
			{"missing code", "", "", "no sign-in code", "Sign-in failed"},
			{"exchange failed", "invalid-code", "", "exchange sign-in code", "Sign-in failed"},
		} {
			ginkgo.It(tc.name, func(ctx ginkgo.SpecContext) {
				t := ginkgo.GinkgoTB()
				f := newFakeT3(t, false)
				var page string
				_, err := Login(ctx, f.srv.URL, LoginOptions{
					Open: func(authURL string) error {
						u, _ := url.Parse(authURL)
						q := u.Query()
						page = visitCallback(t, q, url.Values{
							"state": {q.Get("state")}, "code": {tc.code}, "error": {tc.rejection},
						})
						return nil
					},
				})
				Expect(err).To(HaveOccurred())
				Expect(err.Error()).To(ContainSubstring(tc.appError))
				Expect(page).To(ContainSubstring(tc.browserMessage))
				Expect(page).NotTo(ContainSubstring("approved access"))
			})
		}
	})

	ginkgo.It("rejects mismatched OAuth state", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		f := newFakeT3(t, false)
		_, err := Login(ctx, f.srv.URL, LoginOptions{
			Open: func(authURL string) error {
				u, _ := url.Parse(authURL)
				page := visitCallback(t, u.Query(), url.Values{"code": {"good-code"}, "state": {"mismatch"}})
				Expect(page).To(ContainSubstring("Sign-in failed"))
				return nil
			},
		})
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("did not match"))
	})

	ginkgo.It("round-trips credentials through secret storage", func(ctx ginkgo.SpecContext) {
		secrets := memorySecrets{}
		const address = "http://localhost:4000"
		Expect(SignedIn(ctx, secrets, address)).Error().To(MatchError(ErrSignInNeeded))
		want := Credentials{BaseURL: address, ClientID: "c", Token: token{AccessToken: "abc", ExpiresAt: time.Now().Add(time.Hour)}}
		Expect(SaveCredentials(ctx, secrets, want)).To(Succeed())
		for _, other := range []string{"http://localhost:5000", address + "/other"} {
			if c, err := SignedIn(ctx, secrets, other); !errors.Is(err, ErrSignInNeeded) || c.Token.AccessToken != "" {
				ginkgo.Fail(fmt.Sprintf("sign-in for %s was accepted at %s", address, other))
			}
		}
		got, err := SignedIn(ctx, secrets, address+"/")
		Expect(err).NotTo(HaveOccurred())
		Expect(got.Token.AccessToken).To(Equal("abc"))
		Expect(got.BaseURL).To(Equal(want.BaseURL))
		want.Token.ExpiresAt = time.Now().Add(-time.Minute)
		Expect(SaveCredentials(ctx, secrets, want)).To(Succeed())
		Expect(SignedIn(ctx, secrets, address)).Error().To(MatchError(ErrSignInNeeded))
		Expect(DeleteCredentials(ctx, secrets)).To(Succeed())
		Expect(LoadCredentials(ctx, secrets)).Error().To(MatchError(ErrSignInNeeded))
	})
})
