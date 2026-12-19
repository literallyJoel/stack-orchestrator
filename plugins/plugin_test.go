package plugins_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/literallyJoel/stack-orchestrator/pkg/pluginsdk/manifest"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = ginkgo.Describe("Bundled plugins", func() {
	files, err := filepath.Glob("*/plugin.json")
	ginkgo.It("declare valid manifests with no dependency cycles", func() {
		Expect(err).NotTo(HaveOccurred())
		Expect(files).NotTo(BeEmpty(), "no plugin manifests found")
		var all []*manifest.Manifest
		for _, file := range files {
			dir := filepath.Dir(file)
			m, err := manifest.Load(dir)
			Expect(err).NotTo(HaveOccurred())
			Expect(m.ID).To(Equal(dir))
			all = append(all, m)
		}
		Expect(manifest.CheckSet(all)).To(Succeed())
	})

	ginkgo.It("use only public host packages and their own code, including in tests", func() {
		const repo = "github.com/literallyJoel/stack-orchestrator/"
		for _, file := range files {
			dir := filepath.Dir(file)
			own := "plugins/" + dir
			err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if entry.IsDir() && (entry.Name() == "node_modules" || entry.Name() == "dist") {
					return fs.SkipDir
				}
				if filepath.Ext(path) != ".go" {
					return nil
				}
				f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
				if err != nil {
					return err
				}
				for _, spec := range f.Imports {
					name, err := strconv.Unquote(spec.Path.Value)
					Expect(err).NotTo(HaveOccurred())
					if dep, ok := strings.CutPrefix(name, repo); ok {
						Expect(dep).To(Or(HavePrefix("pkg/"), Equal(own), HavePrefix(own+"/")),
							"%s imports %s, which would tie this plugin to the host checkout", path, name)
					}
				}
				return nil
			})
			Expect(err).NotTo(HaveOccurred())
		}
	})
})
