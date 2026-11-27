package compose

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Compose variables", func() {
	ginkgo.It("include references, defaults and the environment file", func() {
		t := ginkgo.GinkgoTB()
		dir := t.TempDir()
		file := filepath.Join(dir, "compose.yml")
		text := "image: app:${TAG:-latest}\nport: ${PORT}\nuser: $DB_USER\nmode: ${MODE-dev}\n"
		Expect(os.WriteFile(file, []byte(text), 0o600)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(dir, ".env"), []byte("# PORT=1\nDB_USER=secret\n"), 0o600)).To(Succeed())
		got := map[string]Variable{}
		for _, v := range Variables(Project{Files: []string{file}}) {
			got[v.Name] = v
		}
		want := map[string][2]bool{"TAG": {true, false}, "PORT": {false, false}, "DB_USER": {false, true}, "MODE": {true, false}}
		Expect(got).To(HaveLen(len(want)))
		for name, w := range want {
			if v := got[name]; v.HasDefault != w[0] || v.InEnvFile != w[1] || v.Files[0] != "compose.yml" {
				ginkgo.Fail(fmt.Sprintf("%s = %+v, want default %v, in env file %v", name, v, w[0], w[1]))
			}
		}
	})
})
