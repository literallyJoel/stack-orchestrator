package t3

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/sysenv"
)

func FindCLI() (string, bool) { return sysenv.LookPath("t3") }

// Installed reports whether T3 Code is on this machine: its command is
// installed, or an environment answers at baseURL.
func Installed(ctx context.Context, baseURL string) bool {
	_, found := FindCLI()
	return found || ServerRunning(ctx, baseURL)
}

// ServerRunning reports whether a T3 Code environment answers at baseURL. It is
// a quick check, so a stopped T3 does not hang the UI.
func ServerRunning(ctx context.Context, baseURL string) bool {
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, resourceMetadataURL(baseURL), nil)
	if err != nil {
		return false
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

type SignInCode struct {
	ID         string    `json:"id"`
	Credential string    `json:"credential"`
	ExpiresAt  time.Time `json:"expiresAt"`
}

// CreateSignInCode runs `t3 auth pairing create` on this machine and returns the
// code. The code carries read and operate scopes, so the approval page can grant
// any level from read-only to full access. The output is only read, never
// logged, because it is a credential.
func CreateSignInCode(ctx context.Context, bin string, label string) (SignInCode, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	args := []string{"auth", "pairing", "create", "--ttl", "10m", "--label", label, "--json"}
	for _, s := range scopes {
		args = append(args, "--scope", s)
	}
	out, err := sysenv.Output(ctx, "", nil, bin, args...)
	if err != nil {
		return SignInCode{}, err
	}
	return parseSignInCode([]byte(out))
}

func parseSignInCode(out []byte) (SignInCode, error) {
	var c SignInCode
	if err := json.Unmarshal(out, &c); err != nil {
		return SignInCode{}, errors.New("could not read the sign-in code from t3")
	}
	if c.Credential == "" {
		return SignInCode{}, errors.New("t3 printed no sign-in code")
	}
	return c, nil
}

// RevokeSignInCode revokes a code that was not used, so it cannot be spent later.
// A code that was already used is reported as missing, which is not an error.
func RevokeSignInCode(ctx context.Context, bin, id string) error {
	if id == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	_, err := sysenv.Output(ctx, "", nil, bin, "auth", "pairing", "revoke", id)
	return err
}

// projectIDPattern reads the id from `t3 project add`, which prints
// "Added project <id> (<title>) at <path>".
var projectIDPattern = regexp.MustCompile(`Added project (\S+)`)

func AddProject(ctx context.Context, bin, folder, title string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := sysenv.Output(ctx, "", nil, bin, "project", "add", "--title", title, folder)
	if err != nil {
		return "", err
	}
	m := projectIDPattern.FindStringSubmatch(out)
	if m == nil {
		return "", errors.New("t3 added the project but printed no id")
	}
	return m[1], nil
}
