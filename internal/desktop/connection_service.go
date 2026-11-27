package desktop

// ConnectionService chooses the server the app works with.
type ConnectionService struct{ c *Conn }

func (s *ConnectionService) State() ConnectionState { return s.c.State() }

// UseLocal switches to the server on this computer, starting it if needed.
func (s *ConnectionService) UseLocal() error { return s.c.Use(Target{Kind: "local"}) }

// Retry reconnects to the current server.
func (s *ConnectionService) Retry() error {
	return s.c.selectServer(func(settings clientSettings) (Target, error) { return settings.Server, nil })
}
