import { ArrowRight } from "lucide-react";

function Version({ label, value }: { label: string; value: string }) {
  return (
    <div className="version-change-version">
      <dt>{label}</dt>
      <dd title={value}>{value}</dd>
    </div>
  );
}

/** Two versions side by side, such as the app's and the server's, with an arrow between. */
export function VersionChange({ from, to }: { from: { label: string; value: string }; to: { label: string; value: string } }) {
  return (
    <dl className="version-change">
      <Version {...from} />
      <ArrowRight className="version-change-arrow" size={16} aria-hidden="true" />
      <Version {...to} />
    </dl>
  );
}
