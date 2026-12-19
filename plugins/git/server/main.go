// Command git uses core workspace methods for all Git operations. Only
// the forge API is called directly by the plugin.
package main

import plugin "github.com/literallyJoel/stack-orchestrator/plugins/git"

func main() {
	p := plugin.Manifest.New()
	readSettings := func() (settings, error) {
		var s settings
		return s, p.Settings(&s)
	}
	svc := &Service{core: p.Core, forge: newGitHub(), settings: readSettings, assist: p.Feature("agentAssist").Err}
	p.Register(svc)
	for name, tool := range svc.tools() {
		p.Handle(name, tool)
	}
	p.Handle("core.gate.Run", svc.gate)
	p.Handle("deploy.step.Run", svc.deployStep)
	p.Main()
}

type settings struct {
	// GitHubToken is kept in the keychain (writeOnly).
	GitHubToken string `json:"githubToken"`
	// SyncStrategy is how keeping an overlay up to date brings in the base:
	// "rebase" or "merge".
	SyncStrategy string `json:"syncStrategy"`
	// AllowUnpushedDeploys are the stacks whose rollouts may ship commits that
	// no branch of origin has.
	AllowUnpushedDeploys []string `json:"allowUnpushedDeploys"`
	AssistAgent          string   `json:"assistAgent"`
}
