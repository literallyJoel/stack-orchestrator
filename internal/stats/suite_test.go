package stats

import (
	"testing"

	"github.com/onsi/ginkgo/v2"
	"github.com/onsi/gomega"
)

func TestStats(t *testing.T) {
	gomega.RegisterFailHandler(ginkgo.Fail)
	// synctest.Test needs the real *testing.T to run with a virtual clock.
	describeSampler(t)
	ginkgo.RunSpecs(t, "Stats")
}
