package store

import (
	"bytes"
	"os"
	"path/filepath"
	"sync"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("File storage", func() {
	ginkgo.It("publishes one complete file under concurrent replacement", func() {
		t := ginkgo.GinkgoTB()
		path := filepath.Join(t.TempDir(), "settings")
		Expect(os.WriteFile(path, nil, 0o600)).To(Succeed())
		var writers sync.WaitGroup
		for i := range 16 {
			writers.Go(func() {
				defer ginkgo.GinkgoRecover()
				Expect(WriteFile(path, bytes.Repeat([]byte{byte(i)}, 256*1024), 0o644)).To(Succeed())
			})
		}
		writers.Wait()
		data, err := os.ReadFile(path)
		Expect(err).NotTo(HaveOccurred())
		Expect(data).To(HaveLen(256 * 1024))
		Expect(bytes.Count(data, data[:1])).To(Equal(len(data)))
		st, err := os.Stat(path)
		Expect(err).NotTo(HaveOccurred())
		Expect(st.Mode().Perm()).To(BeNumerically("==", 0o600))
	})

	ginkgo.It("replaces a symlink with a private settings file", func() {
		t := ginkgo.GinkgoTB()
		base := t.TempDir()
		dir := filepath.Join(base, "app")
		Expect(os.Mkdir(dir, 0o700)).To(Succeed())
		target := filepath.Join(base, "unrelated.json")
		Expect(os.WriteFile(target, []byte("original"), 0o600)).To(Succeed())
		path := filepath.Join(dir, "settings.json")
		Expect(os.Symlink(target, path)).To(Succeed())
		Expect(WriteJSON(path, map[string]string{"workspaceRoot": base})).To(Succeed())
		info, err := os.Lstat(path)
		Expect(err).NotTo(HaveOccurred())
		Expect(info.Mode().IsRegular()).To(BeTrue())
		Expect(info.Mode().Perm()).To(BeNumerically("==", 0o600))
		data, err := os.ReadFile(target)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(data)).To(Equal("original"))
	})
})
