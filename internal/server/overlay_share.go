package server

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"sync"
	"time"

	"github.com/literallyJoel/stack-orchestrator/internal/config"
	"github.com/literallyJoel/stack-orchestrator/internal/identity"
	"github.com/literallyJoel/stack-orchestrator/internal/jobs"
	"github.com/literallyJoel/stack-orchestrator/internal/overlay"
	"github.com/literallyJoel/stack-orchestrator/internal/sysenv"
	"github.com/literallyJoel/stack-orchestrator/internal/workspace"
)

// Review waits for every probe, including remotes that never answer.
const remoteCheckTimeout = 20 * time.Second

// OverlayShare is an overlay as text to paste into a chat.
type OverlayShare struct {
	Text string `json:"text"`
	// NoOrigin lists the overlay's repos that have no origin remote, which the
	// person importing it can match only by folder name.
	NoOrigin []string `json:"noOrigin"`
}

// Share returns an overlay as text that Import reads. Its env and anything
// else about this workspace stay out. Steps run commands, so they are included
// only with includeSteps, and the person importing chooses whether to keep them.
func (s *OverlayService) Share(id string, includeSteps bool) (OverlayShare, error) {
	root, set, err := s.d.settings()
	if err != nil {
		return OverlayShare{}, err
	}
	o, err := set.FindOverlay(id)
	if err != nil {
		return OverlayShare{}, err
	}
	ctx, cancel := requestContext()
	defer cancel()
	repos := make([]workspace.Repo, len(o.Repos))
	for i, r := range o.Repos {
		repos[i] = workspace.Repo{Name: r.Repo, Path: workspace.RepoPath(root, r.Repo)}
	}
	origins := workspace.OriginURLs(ctx, repos)
	if err := ctx.Err(); err != nil {
		return OverlayShare{}, err
	}
	noOrigin := []string{}
	for _, r := range repos {
		if origins[r.Name] == "" {
			noOrigin = append(noOrigin, r.Name)
		}
	}
	text, err := config.ShareOverlay(o, origins, includeSteps)
	return OverlayShare{Text: text, NoOrigin: noOrigin}, err
}

// OverlayImport is what importing a shared overlay would add.
type OverlayImport struct {
	// Name is the shared overlay's name, as an overlay ID.
	Name string `json:"name"`
	// FreeName is Name when no overlay or leftover folder has it, and otherwise
	// Name with a number added.
	FreeName string `json:"freeName"`
	// Same is true when the overlay called Name has the same repos and branches.
	Same  bool         `json:"same,omitempty"`
	Repos []ImportRepo `json:"repos"`
}

// ImportRepo is a repo of a shared overlay, and the workspace repo it matched.
type ImportRepo struct {
	// Origin is its origin URL, "" when the sharer's repo had none. SharedAs
	// is its folder name on the sharer's computer.
	Origin   string       `json:"origin"`
	SharedAs string       `json:"sharedAs"`
	Branch   string       `json:"branch"`
	Pre      config.Steps `json:"pre,omitempty"`
	Post     config.Steps `json:"post,omitempty"`
	// Repo is the workspace repo it matched, "" when there is none. MatchedBy
	// says how: "origin", the same origin in any URL form, or "name", the same
	// folder name when either repo has no origin to compare.
	Repo      string `json:"repo"`
	MatchedBy string `json:"matchedBy,omitempty"`
	// BranchSource is where the matched repo has the branch: "local", "origin"
	// when only origin's copy has been fetched, or "" when it must be fetched.
	BranchSource string `json:"branchSource,omitempty"`
	// ApplyProblem blocks activation but still allows saving the overlay.
	ApplyProblem string `json:"applyProblem,omitempty"`
	// For a repo the workspace lacks, CloneFolder is the folder a clone goes
	// in, and CloneProblem why it cannot be cloned, "" when it can.
	// RemoteHasBranch is whether its origin has the branch.
	CloneFolder     string `json:"cloneFolder,omitempty"`
	CloneProblem    string `json:"cloneProblem,omitempty"`
	RemoteHasBranch bool   `json:"remoteHasBranch,omitempty"`
}

// PreviewImport reads a shared overlay and matches each of its repos to a
// workspace repo. For a repo the workspace lacks, it asks the origin whether
// git can reach it, to offer a clone. It changes nothing.
func (s *OverlayService) PreviewImport(text string) (OverlayImport, error) {
	share, err := config.ParseOverlayShare(text)
	if err != nil {
		return OverlayImport{}, err
	}
	root, set, err := s.d.settings()
	if err != nil {
		return OverlayImport{}, err
	}
	name, err := overlay.ID(share.Name)
	if err != nil {
		return OverlayImport{}, err
	}
	free, err := freeID(root, set, name)
	if err != nil {
		return OverlayImport{}, err
	}
	ctx, cancel := requestContext()
	defer cancel()
	matched, err := matchShared(ctx, root, share)
	if err != nil {
		return OverlayImport{}, err
	}
	repos := matched.repos
	var wg sync.WaitGroup
	for i := range repos {
		wg.Go(func() {
			r := &repos[i]
			if r.Repo == "" {
				checkClone(ctx, root, r)
			} else if err := overlay.CheckWorktree(ctx, root, free, r.Repo, r.Branch); err != nil {
				r.ApplyProblem = err.Error()
			}
		})
	}
	wg.Wait()
	existing, exists := set.LookupOverlay(name)
	return OverlayImport{Name: name, FreeName: free, Same: exists && matched.sameBranches(existing.Repos), Repos: repos}, nil
}

// An origin match wins even if an earlier folder would match by name.
func matchRepo(origins, byRemote map[string]string, shared config.SharedRepo) (string, string) {
	if name := byRemote[workspace.RemoteKey(shared.Origin)]; name != "" {
		return name, "origin"
	}
	if origin, ok := origins[shared.Repo]; ok && (shared.Origin == "" || origin == "") {
		return shared.Repo, "name"
	}
	return "", ""
}

type sharedMatches struct {
	repos    []ImportRepo
	branches map[string]string
	fetch    []string
}

// Rebuild the matches for each request. Clones and origin changes can happen
// between review and import.
func matchShared(ctx context.Context, root string, share config.SharedOverlay) (sharedMatches, error) {
	repos, err := workspace.Discover(root)
	if err != nil {
		return sharedMatches{}, err
	}
	origins := workspace.OriginURLs(ctx, repos)
	if err := ctx.Err(); err != nil {
		return sharedMatches{}, err
	}
	byRemote := make(map[string]string, len(repos))
	// Discover returns folder names in order. Keep the first clone of each remote.
	for _, repo := range repos {
		key := workspace.RemoteKey(origins[repo.Name])
		if key != "" && byRemote[key] == "" {
			byRemote[key] = repo.Name
		}
	}
	matched := sharedMatches{branches: make(map[string]string)}
	for _, shared := range share.Repos {
		repo, by := matchRepo(origins, byRemote, shared)
		r := ImportRepo{
			Origin: shared.Origin, SharedAs: shared.Repo, Branch: shared.Branch,
			Pre: shared.Pre, Post: shared.Post, Repo: repo, MatchedBy: by,
		}
		if repo != "" {
			if _, exists := matched.branches[repo]; exists {
				return sharedMatches{}, fmt.Errorf("%s is listed twice in the shared overlay", repo)
			}
			matched.branches[repo] = shared.Branch
			r.BranchSource = workspace.BranchSource(ctx, workspace.RepoPath(root, repo), shared.Branch)
			if r.BranchSource != "local" && origins[repo] != "" {
				matched.fetch = append(matched.fetch, repo)
			}
		}
		matched.repos = append(matched.repos, r)
	}
	return matched, nil
}

func (m sharedMatches) sameBranches(have []config.OverlayRepo) bool {
	if len(m.branches) != len(m.repos) || len(have) != len(m.repos) {
		return false
	}
	return maps.Equal(overlayBranches(have), m.branches)
}

func checkClone(ctx context.Context, root string, r *ImportRepo) {
	if r.Origin == "" {
		r.CloneProblem = "It had no origin remote where it was shared, so there is nothing to clone."
		return
	}
	folder, err := workspace.CloneFolder(r.Origin)
	if err != nil {
		r.CloneProblem = err.Error()
		return
	}
	r.CloneFolder = folder
	if err := workspace.CheckCloneDestination(root, folder); err != nil {
		r.CloneProblem = err.Error()
		return
	}
	ctx, cancel := context.WithTimeout(ctx, remoteCheckTimeout)
	defer cancel()
	r.RemoteHasBranch, err = workspace.RemoteHasBranch(ctx, r.Origin, r.Branch)
	if err != nil {
		reason := err.Error()
		if failed, ok := errors.AsType[*sysenv.Error](err); ok {
			reason = failed.Reason
		}
		r.CloneProblem = "Git can't reach it with your credentials: " + reason
	}
}

// Import adds a shared overlay, called name, as a job. Every repo must be in
// the workspace. It first fetches origin in each repo that has the branch
// only on origin or not at all. The shared steps are kept only with
// acceptSteps. With activate, the active stack then runs from the overlay.
func (s *OverlayService) Import(text, name string, acceptSteps, activate bool) (jobs.Info, error) {
	share, err := config.ParseOverlayShare(text)
	if err != nil {
		return jobs.Info{}, err
	}
	return s.d.startOverlayJob(func() (overlayJob, error) {
		root, set, err := s.d.settings()
		if err != nil {
			return overlayJob{}, err
		}
		id, err := freeName(root, set, name)
		if err != nil {
			return overlayJob{}, err
		}
		if activate {
			if _, err := set.FindStack(set.ActiveStackID); err != nil {
				return overlayJob{}, errors.New("choose a stack before applying an overlay")
			}
		}
		ctx, cancel := requestContext()
		defer cancel()
		matched, err := matchShared(ctx, root, share)
		if err != nil {
			return overlayJob{}, err
		}
		repos := make([]config.OverlayRepo, 0, len(matched.repos))
		for _, r := range matched.repos {
			if r.Repo == "" {
				return overlayJob{}, fmt.Errorf("the workspace has no repo matching %s. Clone it first", cmp.Or(r.Origin, r.SharedAs))
			}
			repo := config.OverlayRepo{Repo: r.Repo, Branch: r.Branch}
			if acceptSteps {
				repo.Pre, repo.Post = r.Pre, r.Post
			}
			repos = append(repos, repo)
		}
		if err := checkOverlayInput(ctx, root, repos, nil); err != nil {
			return overlayJob{}, err
		}
		success := "Overlay added"
		if activate {
			success = "Overlay added and running"
		}
		return overlayJob{"import overlay " + id, success, func(ctx context.Context, log func(string)) error {
			for _, repo := range matched.fetch {
				log("== fetch " + repo)
				if err := s.d.Fetches.FetchOrigin(workspace.RepoPath(root, repo))(ctx, log); err != nil {
					return fmt.Errorf("could not fetch %s: %w", repo, err)
				}
			}
			for _, r := range matched.repos {
				if workspace.BranchSource(ctx, workspace.RepoPath(root, r.Repo), r.Branch) == "" {
					return fmt.Errorf("%s has no branch %s, here or on origin. Ask whoever shared the overlay to push it", r.Repo, r.Branch)
				}
				if activate {
					if err := overlay.CheckWorktree(ctx, root, id, r.Repo, r.Branch); err != nil {
						return fmt.Errorf("%s: %w", r.Repo, err)
					}
				}
			}
			err := s.d.defineOverlay(root, id, func(o *config.Overlay, exists bool) error {
				if exists {
					return fmt.Errorf("overlay %s already exists", id)
				}
				o.Repos = repos
				return nil
			})
			s.d.overlayCreated(id, identity.App, err)
			if err != nil || !activate {
				return err
			}
			job, err := s.planSwitch(overlaySwitch{to: id})
			if err == nil {
				err = job.run(ctx, log)
			}
			return err
		}}, nil
	})
}
