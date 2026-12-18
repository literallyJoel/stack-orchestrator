package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Managed log containers", func() {
	var p project
	var bin string

	ginkgo.BeforeEach(func() {
		t := ginkgo.GinkgoT()
		p = project{t.TempDir(), settings{Managed: true, Projects: []string{"shop"}, RetentionDays: 3, DiskGiB: 2}}
		bin = t.TempDir()
		t.Setenv("PATH", bin)
		t.Setenv("HOME", t.TempDir())
	})

	ginkgo.It("runs Docker Desktop helpers outside the launcher's PATH for the whole lifecycle", func(ctx ginkgo.SpecContext) {
		tools := filepath.Join(os.Getenv("HOME"), ".docker", "bin")
		Expect(os.MkdirAll(tools, 0700)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(bin, "docker"), []byte("#!/bin/sh\nexec test-compose \"$@\"\n"), 0700)).To(Succeed())
		compose := `#!/bin/sh
set -eu
test -f compose.yaml && test -f vector.json || exit 1
test "$LOG_DAYS:$LOG_GIB" = "3:2"
case " $* " in
  *" up "*) echo running > state ;;
  *" port "*) test -f state && echo 127.0.0.1:9428 ;;
  *" ps "*) echo "store collector" ;;
  *" down "*) echo stopped > state ;;
  *) exit 1 ;;
esac
`
		Expect(os.WriteFile(filepath.Join(tools, "test-compose"), []byte(compose), 0700)).To(Succeed())
		Expect(p.start(ctx)).To(Equal("http://127.0.0.1:9428"))
		Expect(p.running(ctx)).To(BeTrue())
		Expect(p.stop()).To(Succeed())
		Expect(os.ReadFile(filepath.Join(p.dir, "state"))).To(Equal([]byte("stopped\n")))
	})

	ginkgo.It("reports startup failure in settings and search without exposing Docker diagnostics", func(ctx ginkgo.SpecContext) {
		script := "#!/bin/sh\necho 'permission denied on the Docker socket token=private' >&2\nexit 1\n"
		Expect(os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0700)).To(Succeed())
		var s service
		var warning string
		s.connect(ctx, p.cfg, func(msg string) { warning = msg }, p.dir)
		Expect(warning).To(ContainSubstring("permission"))
		Expect(warning).NotTo(ContainSubstring("private"))
		_, err := s.Search(ctx, Query{Stack: "shop", Seconds: 60})
		Expect(err).To(MatchError(warning))
		exit, ok := errors.AsType[*exec.ExitError](err)
		Expect(ok).To(BeTrue())
		Expect(exit.ExitCode()).To(Equal(1))
	})
})
