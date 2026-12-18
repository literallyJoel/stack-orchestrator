package t3

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

// secretName is the plugin secret that holds the sign-in. The token is never
// written to the plugin's settings.
const secretName = "signIn"

// Secrets is where the sign-in is kept: the plugin's secrets in the core
// (pluginsdk.Core).
type Secrets interface {
	GetSecret(ctx context.Context, name string) (string, error)
	SetSecret(ctx context.Context, name, value string) error
	DeleteSecret(ctx context.Context, name string) error
}

// Credentials is a stored sign-in to one T3 environment.
type Credentials struct {
	BaseURL  string `json:"baseUrl"`
	ClientID string `json:"clientId"`
	Token    token  `json:"token"`
}

func (c Credentials) Expired(now time.Time) bool {
	return !c.Token.ExpiresAt.IsZero() && !now.Before(c.Token.ExpiresAt)
}

func (c Credentials) ForAddress(baseURL string) bool {
	return resourceURL(c.BaseURL) == resourceURL(baseURL)
}

func SaveCredentials(ctx context.Context, s Secrets, c Credentials) error {
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return s.SetSecret(ctx, secretName, string(b))
}

// LoadCredentials returns the stored sign-in, or ErrSignInNeeded if there is
// none.
func LoadCredentials(ctx context.Context, s Secrets) (Credentials, error) {
	text, err := s.GetSecret(ctx, secretName)
	if err != nil {
		return Credentials{}, err
	}
	if text == "" {
		return Credentials{}, ErrSignInNeeded
	}
	var c Credentials
	if err := json.Unmarshal([]byte(text), &c); err != nil {
		return Credentials{}, fmt.Errorf("stored T3 sign-in is unreadable: %w", err)
	}
	return c, nil
}

// DeleteCredentials removes the stored sign-in. A missing one is not an error.
func DeleteCredentials(ctx context.Context, s Secrets) error {
	return s.DeleteSecret(ctx, secretName)
}

// SignedIn never hands a caller the credentials for a different T3 environment.
func SignedIn(ctx context.Context, s Secrets, baseURL string) (Credentials, error) {
	c, err := LoadCredentials(ctx, s)
	if err != nil {
		return Credentials{}, err
	}
	if !c.ForAddress(baseURL) || c.Expired(time.Now()) {
		return Credentials{}, ErrSignInNeeded
	}
	return c, nil
}

// Client opens an MCP session on first use with this sign-in. A thread run
// re-reads the sign-in from s as it goes.
func (c Credentials) Client(s Secrets) *Client {
	cl := newMCPClient(c.BaseURL, c.Token.AccessToken)
	// An omitted OAuth scope means the requested scopes were granted.
	cl.readOnly = c.Token.Scope != "" && !slices.Contains(strings.Fields(c.Token.Scope), operateScope)
	cl.secrets = s
	return cl
}
