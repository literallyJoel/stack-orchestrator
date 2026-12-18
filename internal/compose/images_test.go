package compose

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Stack images", func() {
	ginkgo.It("belong to the stack and retain a tag", ginkgo.Label("docker"), func(specCtx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		if exec.Command("docker", "info").Run() != nil {
			ginkgo.Skip("docker is not available")
		}
		dir := t.TempDir()
		files := map[string]string{
			"Dockerfile": "FROM alpine:latest\nCMD [\"sleep\", \"600\"]\n",
			"compose.yml": `services:
  built:
    build: .
    stop_grace_period: 1s
  pulled:
    image: alpine:latest
    command: ["sleep", "600"]
    stop_grace_period: 1s
`,
		}
		for name, content := range files {
			Expect(os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600)).To(Succeed())
		}
		st := Project{Name: "so-images-" + filepath.Base(dir), Files: []string{filepath.Join(dir, "compose.yml")}}
		image := st.Name + "-built"
		ginkgo.DeferCleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			_ = Command(st, "down", "--volumes", "--remove-orphans", "--timeout", "1")(ctx, func(string) {})
			_, _ = st.Docker(ctx, "image", "rm", image+":latest", image+":kept")
		})
		Expect(Up(st)(specCtx, func(line string) { t.Log(line) })).To(Succeed())

		images, err := Images(specCtx, st)
		Expect(err).NotTo(HaveOccurred())
		Expect(images).To(HaveLen(1))
		Expect(images["built"]).NotTo(BeEmpty())
		Expect(TagImages(specCtx, st, images, "kept", func(string) {})).To(Succeed())
		Expect(st.Docker(specCtx, "image", "inspect", "--format", "{{.ID}}", image+":kept")).To(Equal(images["built"] + "\n"))
		Expect(TagImages(specCtx, st, map[string]string{"pulled": images["built"]}, "kept", func(string) {})).To(HaveOccurred(), "tagged an image the stack pulls")
	})
})
