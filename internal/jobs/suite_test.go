package jobs

import (
	"testing"

	"github.com/onsi/ginkgo/v2"
	"github.com/onsi/gomega"
)

func TestJobs(t *testing.T) {
	gomega.RegisterFailHandler(ginkgo.Fail)
	// synctest.Test needs the real *testing.T to run with a virtual clock.
	describeOutput(t)
	ginkgo.RunSpecs(t, "Jobs")
}
