//go:build live

// These tests run against a real T3 Code environment. Run them with -tags live.
package t3

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// approvalAccess is the access level sent with the pairing code: Supervised.
const approvalAccess = "approval-required"

// approveWithCode submits the sign-in code for the request in authURL, then
// follows the redirect back to the app's local listener.
func approveWithCode(ctx context.Context, authURL, codeFile string) error {
	raw, err := os.ReadFile(codeFile)
	if err != nil {
		return err
	}
	code := strings.TrimSpace(string(raw))
	u, err := url.Parse(authURL)
	if err != nil {
		return err
	}
	q := u.Query()
	authorization := map[string]string{
		"response_type":         q.Get("response_type"),
		"client_id":             q.Get("client_id"),
		"redirect_uri":          q.Get("redirect_uri"),
		"code_challenge":        q.Get("code_challenge"),
		"code_challenge_method": q.Get("code_challenge_method"),
		"state":                 q.Get("state"),
		"resource":              q.Get("resource"),
	}
	body, err := json.Marshal(map[string]any{
		"authorization": authorization,
		"decision":      map[string]any{"_tag": "pairing-code", "access": approvalAccess, "code": code},
	})
	if err != nil {
		return err
	}
	origin := u.Scheme + "://" + u.Host
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+"/oauth/mcp/decision", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	var out struct {
		RedirectTo string `json:"redirectTo"`
		Message    string `json:"message"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("T3 refused the code: %s %s", resp.Status, out.Message)
	}
	fmt.Println("STEP code accepted, following redirect to the app")
	go func() {
		r, err := client.Get(out.RedirectTo)
		if err == nil {
			_ = r.Body.Close()
		}
	}()
	return nil
}

var _ = ginkgo.Describe("Live T3 connection", func() {
	// This spec runs against a real T3 Code environment. It is skipped unless
	// T3_LIVE_BASE and T3_LIVE_CODE_FILE are set. The code file holds the
	// one-time sign-in code the user provided. The test submits it for
	// Supervised access, the same as pasting it on T3's approval page.
	ginkgo.It("signs in and reads from a real T3 environment", ginkgo.Label("live"), func() {
		base := os.Getenv("T3_LIVE_BASE")
		codeFile := os.Getenv("T3_LIVE_CODE_FILE")
		if base == "" || codeFile == "" {
			ginkgo.Skip("set T3_LIVE_BASE and T3_LIVE_CODE_FILE to run against a real T3 Code environment")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()

		creds, err := Login(ctx, base, LoginOptions{
			Open: func(authURL string) error {
				fmt.Println("STEP sign-in request created")
				return approveWithCode(ctx, authURL, codeFile)
			},
		})
		Expect(err).NotTo(HaveOccurred())
		fmt.Println("STEP token issued, scope:", creds.Token.Scope)
		client := creds.Client(nil)
		projects, err := client.Projects(ctx)
		Expect(err).NotTo(HaveOccurred())
		fmt.Printf("STEP projects %d\n", len(projects))
		caps, err := client.Capabilities(ctx)
		Expect(err).NotTo(HaveOccurred())
		models := caps.Models
		fmt.Println("STEP ceiling", caps.Ceiling)
		fmt.Printf("STEP models %d\n", len(models))
		for _, m := range models {
			fmt.Printf("MODEL %s %s %s\n", m.ProviderInstanceID, m.Model, m.Label)
		}
	})
})
