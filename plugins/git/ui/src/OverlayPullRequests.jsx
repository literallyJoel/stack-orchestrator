import { PullRequestBadge, pullRequestOf } from "./PullRequests.jsx";
import { usePullRequests } from "./hooks.js";
import "./style.css";

/** The overlay.badges placement: the open pull request of each of the overlay's branches, with its CI. */
export default function OverlayPullRequests({ overlay }) {
  const { data } = usePullRequests();
  const several = overlay.repos.length > 1;
  return overlay.repos.map(({ repo, branch }) => {
    const pr = pullRequestOf(data, repo, branch);
    return pr && <PullRequestBadge key={repo} pr={pr} repo={several ? repo : undefined} />;
  });
}
