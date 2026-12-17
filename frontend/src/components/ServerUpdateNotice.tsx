import { useState } from "react";
import { ArrowUpCircle } from "lucide-react";
import { serverApi } from "@/lib/api";
import { useUpdateInfo } from "@/lib/appUpdates";
import { can, kind } from "@/lib/host";
import { updateServer } from "@/lib/serverUpdate";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { ReleaseNotes, ReleasePreview } from "./ReleaseNotes";
import { RailNotice } from "./RailNotice";
import { UpdateServerButton } from "./ServerUpdate";
import { VersionChange } from "./VersionChange";

export function ServerUpdateNotice() {
  const allowed = kind === "web" && can("ServerService.Update");
  const [info] = useUpdateInfo("server:update", allowed ? serverApi.updates : undefined);
  const [confirming, setConfirming] = useState(false);
  if (!info?.available) return null;
  const range = { from: info.version, to: info.latest, url: info.url };

  return (
    <RailNotice icon={<ArrowUpCircle size={14} />} title="Server update" detail={<ReleasePreview range={range}>{`${info.version} → ${info.latest}`}</ReleasePreview>}>
      <Dialog open={confirming} onOpenChange={setConfirming}>
        <UpdateServerButton local={false} size="sm" onStart={() => setConfirming(true)} />
        <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-md">
          <DialogHeader>
            <DialogTitle>Update the server</DialogTitle>
            <DialogDescription>
              The server installs {info.latest} and restarts on it, and then this page needs loading again. Jobs must have finished first.
            </DialogDescription>
          </DialogHeader>
          <VersionChange from={{ label: "Server", value: info.version }} to={{ label: "Latest", value: info.latest }} />
          <ReleaseNotes range={range} />
          <DialogFooter>
            <Button variant="outline" onClick={() => setConfirming(false)}>Cancel</Button>
            <Button onClick={() => { setConfirming(false); void updateServer(); }}>Update server</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </RailNotice>
  );
}
