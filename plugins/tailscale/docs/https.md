# Serving a plugin over tailnet HTTPS

The server part of Tailscale owns the additive `tailscale.https` point.
It serves one running contributor at the root of the tailnet hostname on
port 443. With no contributor or more than one, it stops the listener and
reports the reason in the plugin card. Sharing an origin would also share
cookies and browser storage.

To contribute, list `tailscale` as an optional dependency and declare
`{ "point": "tailscale.https", "version": "^0.1.0" }` in `contributes`.

- Before reporting ready, listen for HTTP at `http.sock` in your private
  plugin data directory. Keep the directory at mode 0700 and the socket at
  0600. First-party plugins can use [authhttp.Listen](../../internal/authhttp/http.go).
- The proxy preserves the browser’s Host and WebSocket upgrades. It replaces
  `X-Stack-Orchestrator-User` with the tailnet login returned by WhoIs. An
  empty value means there is no verified user, including on tagged devices.
- Trust that header only on the private socket. Deny missing or unlisted
  users and check the browser origin. The contributor owns authorization.
  Calls through this socket must never receive local owner privileges.

The socket trusts processes running as the server’s OS account. Keep the
server and its installed plugins under an account you trust.
