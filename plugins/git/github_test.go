package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// fakeGitHub answers the API paths in answers, with status 200, and anything
// else with 404. It fails the test if a call lacks the token.
func fakeGitHub(t testing.TB, answers map[string]string) *github {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer ginkgo.GinkgoRecover()

		Expect(r.Header.Get("Authorization")).To(Equal("Bearer tok"))
		body, ok := answers[r.URL.RequestURI()]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			body = `{"message":"Not Found"}`
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	g := newGitHub()
	g.api = srv.URL
	return g
}

const pullsPath = "/repos/acme/web/pulls?state=open&sort=updated&direction=desc&per_page=100"

func checks(sha, runs, status string) map[string]string {
	return map[string]string{
		"/repos/acme/web/commits/" + sha + "/check-runs?per_page=100": `{"check_runs":[` + runs + `]}`,
		"/repos/acme/web/commits/" + sha + "/status":                  status,
	}
}

var _ = ginkgo.Describe("GitHub client", func() {
	ginkgo.It("recognises supported remote forms and links to comparisons", func() {
		g := newGitHub()
		for _, origin := range []string{
			"git@github.com:acme/web.git",
			"ssh://git@github.com/acme/web.git",
			"https://github.com/acme/web.git",
			"https://github.com/acme/web",
		} {
			repo, ok := g.Repo(origin)
			if got := g.CompareURL(repo, "main", "feat/login"); !ok || got != "https://github.com/acme/web/compare/main...feat/login" {
				ginkgo.Fail(fmt.Sprintf("%s: got %q, %v", origin, got, ok))
			}
		}
		for _, origin := range []string{
			"",
			"git@gitlab.com:acme/web.git",
			"https://github.example.com/acme/web.git",
			"/srv/git/web.git",
			"https://github.com/acme",
		} {
			if repo, ok := g.Repo(origin); ok {
				ginkgo.Fail(fmt.Sprintf("%s: got %q, want none", origin, repo))
			}
		}
	})

	ginkgo.It("escapes branch names in comparison URLs", func() {
		Expect(newGitHub().CompareURL("acme/web", "main", "fix/50%#1")).To(Equal("https://github.com/acme/web/compare/main...fix/50%25%231"))
	})

	ginkgo.Context("recognises replacements for cancelled checks", func() {
		const cancelled = `{"id":50,"name":"Test","app":{"id":1},"status":"completed","conclusion":"cancelled"}`
		for _, tc := range []struct{ name, other, want string }{
			{"new success", `{"id":51,"name":"Test","app":{"id":1},"status":"completed","conclusion":"success"}`, "success"},
			{"replacement running", `{"id":51,"name":"Test","app":{"id":1},"status":"in_progress"}`, "pending"},
			{"previous success", `{"id":49,"name":"Test","app":{"id":1},"status":"completed","conclusion":"success"}`, "failure"},
			{"different app", `{"id":51,"name":"Test","app":{"id":2},"status":"completed","conclusion":"success"}`, "failure"},
			{"different check", `{"id":51,"name":"Lint","app":{"id":1},"status":"completed","conclusion":"success"}`, "failure"},
		} {
			ginkgo.It(tc.name, func(ctx ginkgo.SpecContext) {
				t := ginkgo.GinkgoTB()
				g := fakeGitHub(t, checks("head", tc.other+","+cancelled, `{"total_count":0}`))
				Expect(g.ci(ctx, "tok", "acme/web", "head")).To(Equal(tc.want))
			})
		}
	})

	ginkgo.It("lists open pull requests with CI status", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		answers := map[string]string{pullsPath: `[
		{"number":12,"title":"Add login","html_url":"https://github.com/acme/web/pull/12","draft":false,"updated_at":"2026-12-14T10:00:00Z",
		 "user":{"login":"ana"},"head":{"ref":"feat/login","sha":"a1","repo":{"full_name":"Acme/Web"}},"base":{"ref":"main"}},
		{"number":7,"title":"Fix typo","html_url":"https://github.com/acme/web/pull/7","draft":true,"updated_at":"2026-12-13T10:00:00Z",
		 "user":{"login":"bo"},"head":{"ref":"main","sha":"b2","repo":{"full_name":"bo/web"}},"base":{"ref":"main"}},
		{"number":5,"title":"Old","html_url":"u","updated_at":"2026-12-12T10:00:00Z","user":{"login":"cy"},"head":{"ref":"x","sha":"c3","repo":null},"base":{"ref":"main"}},
		{"number":4,"title":"Untested","html_url":"u","updated_at":"2026-12-11T10:00:00Z","user":{"login":"cy"},"head":{"ref":"y","sha":"d4","repo":{"full_name":"acme/web"}},"base":{"ref":"main"}}
	]`}
		// #12: Actions passed, but an older CI's status failed. #7: one run still
		// going. #5: only a passing status. #4: no checks, which GitHub still
		// reports as a pending status.
		for _, c := range []map[string]string{
			checks("a1", `{"status":"completed","conclusion":"success"},{"status":"completed","conclusion":"skipped"}`, `{"state":"failure","total_count":1}`),
			checks("b2", `{"status":"completed","conclusion":"success"},{"status":"in_progress","conclusion":null}`, `{"state":"pending","total_count":0}`),
			checks("c3", ``, `{"state":"success","total_count":2}`),
			checks("d4", ``, `{"state":"pending","total_count":0}`),
		} {
			for k, v := range c {
				answers[k] = v
			}
		}
		got, err := fakeGitHub(t, answers).PullRequests(ctx, "tok", "acme/web")
		Expect(err).NotTo(HaveOccurred())
		want := []PullRequest{
			{Number: 12, Title: "Add login", URL: "https://github.com/acme/web/pull/12", Author: "ana", Branch: "feat/login", Base: "main", LocalBranch: "feat/login", CI: "failure",
				Updated: time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)},
			// A fork's head, even one named like a branch of the repo, is fetched into pr/<number>.
			{Number: 7, Title: "Fix typo", URL: "https://github.com/acme/web/pull/7", Author: "bo", Draft: true, Branch: "main", Base: "main", Fork: true, LocalBranch: "pr/7", CI: "pending",
				Updated: time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)},
			// A deleted fork has no head repo.
			{Number: 5, Title: "Old", URL: "u", Author: "cy", Branch: "x", Base: "main", Fork: true, LocalBranch: "pr/5", CI: "success", Updated: time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)},
			{Number: 4, Title: "Untested", URL: "u", Author: "cy", Branch: "y", Base: "main", LocalBranch: "y", Updated: time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)},
		}
		Expect(got).To(HaveLen(len(want)))
		for i := range want {
			Expect(got[i]).To(Equal(want[i]))
		}
	})

	ginkgo.It("surfaces GitHub’s error response", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		_, err := fakeGitHub(t, map[string]string{}).PullRequests(ctx, "tok", "acme/web")
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("404"))
		Expect(err.Error()).To(ContainSubstring("access"))
		// A failed check lookup fails the list rather than showing no CI.
		_, err = fakeGitHub(t, map[string]string{pullsPath: `[{"number":1,"head":{"sha":"a1","repo":{"full_name":"acme/web"}}}]`}).PullRequests(ctx, "tok", "acme/web")
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("404"))
	})

	ginkgo.It("waits for rate limit reset before retrying", func(ctx ginkgo.SpecContext) {
		reset := time.Now().Add(time.Hour).Truncate(time.Second)
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(reset.Unix(), 10))
			w.WriteHeader(http.StatusForbidden)
		}))
		defer srv.Close()
		g := newGitHub()
		g.api = srv.URL
		want := "GitHub's rate limit is used up until " + reset.Local().Format("15:04")
		for range 2 {
			if _, err := g.PullRequests(ctx, "tok", "acme/web"); err == nil || err.Error() != want {
				ginkgo.Fail(fmt.Sprintf("got %v, want %q", err, want))
			}
		}
		Expect(calls.Load()).To(BeNumerically("==", 1))
	})

	ginkgo.It("honours Retry-After on secondary limits", func(ctx ginkgo.SpecContext) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(http.StatusTooManyRequests)
		}))
		defer srv.Close()
		g := newGitHub()
		g.api = srv.URL
		if _, err := g.PullRequests(ctx, "tok", "acme/web"); err == nil || !strings.HasPrefix(err.Error(), "GitHub's rate limit is used up until") {
			ginkgo.Fail(fmt.Sprintf("got %v", err))
		}
		if until := time.Until(g.limitedUntil); until < 50*time.Second || until > 70*time.Second {
			ginkgo.Fail(fmt.Sprintf("limited for %s, want a minute", until))
		}
	})

	ginkgo.It("prefers the configured token and finds gh on the login shell's PATH after a desktop launch", func(ctx ginkgo.SpecContext) {
		t := ginkgo.GinkgoTB()
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("PATH", t.TempDir())
		t.Setenv("SHELL", filepath.Join(home, "shell"))
		t.Setenv("GH_TOKEN", "unused-test-token")
		shell := "#!/bin/sh\nshift\nPATH=\"$HOME/bin\" exec /bin/sh -c \"$@\"\n"
		Expect(os.WriteFile(os.Getenv("SHELL"), []byte(shell), 0o700)).To(Succeed())
		bin := filepath.Join(home, "bin")
		Expect(os.Mkdir(bin, 0o700)).To(Succeed())
		gh := "#!/bin/sh\n[ \"$*\" = 'auth token --hostname github.com' ] && printf 'from-gh\\n'\n"
		path := filepath.Join(bin, "gh")
		Expect(os.WriteFile(path, []byte(gh), 0o700)).To(Succeed())
		Expect(githubToken(ctx, "configured")).To(Equal("configured"))
		Expect(githubToken(ctx, "")).To(Equal("from-gh"))

		Expect(os.WriteFile(path, []byte("#!/bin/sh\necho partial\necho private >&2\nexit 1\n"), 0o700)).To(Succeed())
		token, err := githubToken(ctx, "")
		Expect(token).To(BeEmpty())
		Expect(err).To(MatchError(ContainSubstring("Sign in")))
		Expect(err.Error()).NotTo(ContainSubstring("private"))

		Expect(os.WriteFile(path, []byte("#!/missing-interpreter\n"), 0o700)).To(Succeed())
		_, err = githubToken(ctx, "")
		Expect(err).To(MatchError(ContainSubstring("Couldn’t run the GitHub CLI")))
	})

	ginkgo.It("opens pull requests and explains refusals", func(ctx ginkgo.SpecContext) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer ginkgo.GinkgoRecover()

			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.Method != http.MethodPost || r.URL.Path != "/repos/acme/web/pulls" || r.Header.Get("Authorization") != "Bearer tok" {
				ginkgo.Fail(fmt.Sprintf("%s %s %v: %v", r.Method, r.URL, body, err))
			}
			if body["head"] == "dup" {
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = w.Write([]byte(`{"message":"Validation Failed","errors":[{"message":"A pull request already exists for acme:dup."}]}`))
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"number":9,"title":"Add login","html_url":"https://github.com/acme/web/pull/9","draft":true,"user":{"login":"ana"}}`))
		}))
		defer srv.Close()
		g := newGitHub()
		g.api = srv.URL

		got, err := g.CreatePullRequest(ctx, "tok", "acme/web", NewPullRequest{Title: "Add login", Body: "Why", Branch: "feat/login", Base: "main", Draft: true})
		Expect(err).NotTo(HaveOccurred())
		Expect(got.Number).To(BeNumerically("==", 9))
		Expect(got.URL).To(Equal("https://github.com/acme/web/pull/9"))
		Expect(got.Author).To(Equal("ana"))
		Expect(got.Draft).To(BeTrue())
		Expect(got.Branch).To(Equal("feat/login"))
		Expect(got.Base).To(Equal("main"))
		_, err = g.CreatePullRequest(ctx, "tok", "acme/web", NewPullRequest{Title: "Again", Branch: "dup", Base: "main"})
		if want := "GitHub answered 422 Unprocessable Entity: Validation Failed: A pull request already exists for acme:dup."; err == nil || err.Error() != want {
			ginkgo.Fail(fmt.Sprintf("got %v, want %q", err, want))
		}
	})
})
