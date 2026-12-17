package t3

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/oauth2"
)

// scopes are both orchestration scopes. The access level is chosen on T3's
// approval page, which can grant read-only, supervised or full access.
const operateScope = "orchestration:operate"

var scopes = []string{"orchestration:read", operateScope}

// ClientName is what T3's approval pages show for this app.
const ClientName = "Stack Orchestrator"

// resourceURL is the protected resource a T3 environment serves: its MCP
// endpoint. Sign-in tokens are issued for it.
func resourceURL(baseURL string) string { return strings.TrimRight(baseURL, "/") + "/mcp" }

// resourceMetadataURL is where a T3 environment describes its sign-in.
func resourceMetadataURL(baseURL string) string {
	return strings.TrimRight(baseURL, "/") + "/.well-known/oauth-protected-resource"
}

const loginTimeout = 5 * time.Minute

var errAccessDenied = errors.New("T3 Code declined the sign-in: access_denied")

type metadata struct {
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	RegistrationEndpoint  string `json:"registration_endpoint"`
}

type token struct {
	AccessToken string    `json:"accessToken"`
	Scope       string    `json:"scope"`
	ExpiresAt   time.Time `json:"expiresAt"`
}

func discover(ctx context.Context, client *http.Client, baseURL string) (metadata, error) {
	var resource struct {
		AuthorizationServers []string `json:"authorization_servers"`
	}
	if err := getJSON(ctx, client, resourceMetadataURL(baseURL), &resource); err != nil {
		return metadata{}, fmt.Errorf("T3 Code at %s has no sign-in: %w", baseURL, err)
	}
	if len(resource.AuthorizationServers) == 0 {
		return metadata{}, errors.New("T3 Code did not name an authorisation server")
	}
	var meta metadata
	issuer := strings.TrimRight(resource.AuthorizationServers[0], "/")
	if err := getJSON(ctx, client, issuer+"/.well-known/oauth-authorization-server", &meta); err != nil {
		return metadata{}, fmt.Errorf("read T3 sign-in settings: %w", err)
	}
	if meta.AuthorizationEndpoint == "" || meta.TokenEndpoint == "" || meta.RegistrationEndpoint == "" {
		return metadata{}, errors.New("T3 sign-in settings are incomplete")
	}
	return meta, nil
}

// register creates a public client for the loopback redirect. T3 accepts any
// localhost port for a registered loopback redirect.
func register(ctx context.Context, client *http.Client, meta metadata, redirect string) (string, error) {
	var out struct {
		ClientID string `json:"client_id"`
	}
	body := map[string]any{
		"client_name":                ClientName,
		"redirect_uris":              []string{redirect},
		"token_endpoint_auth_method": "none",
		"grant_types":                []string{"authorization_code"},
		"response_types":             []string{"code"},
	}
	if err := postJSON(ctx, client, meta.RegistrationEndpoint, body, &out); err != nil {
		return "", fmt.Errorf("register with T3 Code: %w", err)
	}
	if out.ClientID == "" {
		return "", errors.New("T3 Code returned no client id")
	}
	return out.ClientID, nil
}

// Keep the T3 JSON decoder here. It also accepts a JSON token response
// served as text/plain, which oauth2.Config.Exchange treats as a form.
func exchange(ctx context.Context, client *http.Client, meta metadata, clientID, redirect, code, verifier, resource string) (token, error) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {redirect},
		"client_id":     {clientID},
		"code_verifier": {verifier},
		"resource":      {resource},
	}
	var out struct {
		ErrorCode   string `json:"error"`
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
		Scope       string `json:"scope"`
	}
	if err := postForm(ctx, client, meta.TokenEndpoint, form, &out); err != nil {
		return token{}, fmt.Errorf("exchange sign-in code: %w", err)
	}
	if out.ErrorCode != "" {
		return token{}, errors.New("T3 Code declined the sign-in code")
	}
	if out.AccessToken == "" {
		return token{}, errors.New("T3 Code returned no access token")
	}
	return token{
		AccessToken: out.AccessToken,
		Scope:       out.Scope,
		ExpiresAt:   time.Now().Add(time.Duration(out.ExpiresIn) * time.Second),
	}, nil
}

// LoginOptions controls the browser sign-in. Open receives the approval URL and
// should open it for the user, and show it in case it does not open. Log
// receives progress lines for the user.
type LoginOptions struct {
	Open func(url string) error
	Log  func(line string)
}

// Login runs the browser sign-in. It returns the credentials once T3 redirects
// back to the local listener, or an error if the user denies it or it times out.
func Login(ctx context.Context, baseURL string, opts LoginOptions) (Credentials, error) {
	log := opts.Log
	if log == nil {
		log = func(string) {}
	}
	client := &http.Client{Timeout: 30 * time.Second}
	meta, err := discover(ctx, client, baseURL)
	if err != nil {
		return Credentials{}, err
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return Credentials{}, fmt.Errorf("open local sign-in listener: %w", err)
	}
	defer func() { _ = listener.Close() }()
	redirect := fmt.Sprintf("http://127.0.0.1:%d/callback", listener.Addr().(*net.TCPAddr).Port)

	clientID, err := register(ctx, client, meta, redirect)
	if err != nil {
		return Credentials{}, err
	}
	verifier, state := oauth2.GenerateVerifier(), rand.Text()
	resource := resourceURL(baseURL)
	config := oauth2.Config{
		ClientID:    clientID,
		RedirectURL: redirect,
		Scopes:      scopes,
		Endpoint:    oauth2.Endpoint{AuthURL: meta.AuthorizationEndpoint},
	}

	type result struct {
		token token
		err   error
	}
	results := make(chan result, 1)
	var handled atomic.Bool
	mux := http.NewServeMux()
	mux.HandleFunc("GET /callback", func(w http.ResponseWriter, r *http.Request) {
		if !handled.CompareAndSwap(false, true) {
			http.Error(w, "This sign-in request was already handled.", http.StatusGone)
			return
		}
		q := r.URL.Query()
		var res result
		switch {
		case q.Get("state") != state:
			res.err = errors.New("sign-in did not match this request; try again")
		case q.Get("error") == "access_denied":
			res.err = errAccessDenied
		case q.Get("error") != "":
			res.err = fmt.Errorf("T3 Code declined the sign-in: %s", q.Get("error"))
		case q.Get("code") == "":
			res.err = errors.New("T3 Code sent no sign-in code")
		default:
			res.token, res.err = exchange(ctx, client, meta, clientID, redirect, q.Get("code"), verifier, resource)
		}
		writeSignInPage(w, res.err)
		results <- res
	})
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = server.Serve(listener) }()
	defer func() { _ = server.Shutdown(context.Background()) }()

	authURL := config.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier), oauth2.SetAuthURLParam("resource", resource))
	if opts.Open != nil {
		if err := opts.Open(authURL); err != nil {
			log("Could not open a browser; open the approval page by hand: " + authURL)
		}
	}
	log("Waiting for you to approve in the browser. Choose the access level, then approve.")

	timeout := time.NewTimer(loginTimeout)
	defer timeout.Stop()
	select {
	case res := <-results:
		if res.err != nil {
			return Credentials{}, res.err
		}
		return Credentials{BaseURL: strings.TrimRight(baseURL, "/"), ClientID: clientID, Token: res.token}, nil
	case <-timeout.C:
		return Credentials{}, errors.New("sign-in timed out. Try Connect again")
	case <-ctx.Done():
		return Credentials{}, ctx.Err()
	}
}

func writeSignInPage(w http.ResponseWriter, err error) {
	message := "Sign-in failed"
	next := "Return to Stack Orchestrator to review the error and try again."
	if err == nil {
		message = "T3 Code approved access"
		next = "You can close this tab and return to Stack Orchestrator."
	} else if errors.Is(err, errAccessDenied) {
		message = "Sign-in declined"
		next = "No access was granted. You can close this tab."
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = fmt.Fprintf(w, `<!doctype html>
<html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>%s · Stack Orchestrator</title>
<style>
body{font:1rem/1.5 system-ui,sans-serif;color:#392637;background:#faeace;margin:0;padding:1.5rem}
main{max-width:28rem;margin:12vh auto;padding:1.5rem;border:1px solid;border-radius:1rem;background:#fff6e6;box-shadow:4px 4px #745267}
h1{font-size:1.5rem;line-height:1.2;margin:.5rem 0}p{margin:0}
@media(prefers-color-scheme:dark){body{background:#281d2c;color:#fff0da}main{background:#3b2b40;box-shadow:4px 4px #150e18}}
</style>
<main><strong>Stack Orchestrator</strong><h1>%s</h1><p>%s</p></main></html>`, message, message, next)
}

func getJSON(ctx context.Context, client *http.Client, u string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	return do(client, req, out)
}

func postJSON(ctx context.Context, client *http.Client, u string, body, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	return do(client, req, out)
}

func postForm(ctx context.Context, client *http.Client, u string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return do(client, req, out)
}

func do(client *http.Client, req *http.Request, out any) error {
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	// Discovery expects a document. Client registration can return 201.
	if req.Method == http.MethodGet && resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s returned %s", req.URL, resp.Status)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("T3 Code returned HTTP %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out)
}
