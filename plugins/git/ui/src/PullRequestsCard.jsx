import { Card, CardContent, CardHeader, CardTitle } from "/sdk/bandstand/card.js";
import { PullRequestList } from "./PullRequests.jsx";
import "./style.css";

/** The dashboard.card placement, also on the Git page: the workspace's open pull requests with their CI. */
export default function PullRequestsCard() {
  return (
    <Card size="sm">
      <CardHeader>
        <CardTitle>
          <h2>Pull requests</h2>
        </CardTitle>
      </CardHeader>
      <CardContent>
        <PullRequestList />
      </CardContent>
    </Card>
  );
}
