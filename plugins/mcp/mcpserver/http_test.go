package mcpserver

import (
	"net"
	"net/http"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("MCP endpoint", func() {
	// This spec restarts an endpoint on the same port straight after closing
	// it, as the MCP plugin and the desktop relay do.
	ginkgo.It("releases the port immediately on close", func() {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		port := ln.Addr().(*net.TCPAddr).Port
		_ = ln.Close()
		for range 200 {
			srv, err := Listen(port, http.NotFoundHandler(), func(error) {})
			Expect(err).NotTo(HaveOccurred())
			Expect(srv.Close()).To(Succeed())
		}
	})
})
