import { useVisibleRefresh } from "./useLogSearch.js";
import { can, navigate, useCanNavigate } from "@stack-orchestrator/ui-sdk";
import { useQuery } from "@stack-orchestrator/plugin-ui/useCall.js";
import { Card, CardContent, CardHeader, CardTitle } from "/sdk/bandstand/card.js";
import { Button } from "/sdk/bandstand/button.js";
import Histogram from "./Histogram.jsx";
import "./style.css";

export default function Volume({ stack }) {
  const counts = useQuery("logs.Volume", [stack.id]);
  useVisibleRefresh(counts, 30000);
  const { data, error } = counts;
  const canOpen = useCanNavigate() && can("logs.Search");
  return (
    <Card size="sm">
      <CardHeader><CardTitle>Logs · Last 15 minutes</CardTitle></CardHeader>
      <CardContent>
        {error ? <p>Log volume unavailable</p> : !data ? <p>Loading…</p> : <Histogram data={{ buckets: data }} />}
        {canOpen && <Button variant="outline" size="sm" onClick={() => navigate({ page: "logs.explore", params: { stack: stack.id } })}>Explore logs</Button>}
      </CardContent>
    </Card>
  );
}
