package main

import (
	"testing"

	"github.com/onsi/ginkgo/v2"
	"github.com/onsi/gomega"
)

func TestGit(t *testing.T) {
	gomega.RegisterFailHandler(ginkgo.Fail)
	// synctest.Test needs the real *testing.T to run with a virtual clock.
	describeService(t)
	ginkgo.RunSpecs(t, "Git")
}
