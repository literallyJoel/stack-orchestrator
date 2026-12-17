import { Hourglass } from "lucide-react";
import type { ConnectionState } from "@/lib/api";
import { RailNotice } from "./RailNotice";

/** Says, while jobs keep the server on this computer on the app's previous version, that it restarts once they end. */
export function LocalRestartNotice({ connection }: { connection: ConnectionState }) {
  if (!connection.restartPending) return null;
  return (
    <RailNotice icon={<Hourglass size={14} />} title="Server restarts after its jobs">
      <p className="rail-notice-wide">
        The server on this computer still runs the app’s previous version. It restarts on this one by itself once its running jobs finish.
      </p>
    </RailNotice>
  );
}
