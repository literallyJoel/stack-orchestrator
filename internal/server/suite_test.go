package server

import (
	"testing"

	"github.com/onsi/ginkgo/v2"
	"github.com/onsi/gomega"
)

func TestServer(t *testing.T) {
	gomega.RegisterFailHandler(ginkgo.Fail)
	// synctest.Test needs the real *testing.T to run with a virtual clock.
	describeMonitor(t)
	describeServicesStats(t)
	ginkgo.RunSpecs(t, "Server")
}
