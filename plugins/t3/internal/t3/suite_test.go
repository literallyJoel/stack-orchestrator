package t3

import (
	"testing"

	"github.com/onsi/ginkgo/v2"
	"github.com/onsi/gomega"
)

func TestT3Client(t *testing.T) {
	gomega.RegisterFailHandler(ginkgo.Fail)
	// synctest.Test needs the real *testing.T to run with a virtual clock.
	describeThread(t)
	ginkgo.RunSpecs(t, "T3 client")
}
