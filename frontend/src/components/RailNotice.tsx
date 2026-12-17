import type { ReactNode } from "react";
import { X } from "lucide-react";

/** A small card under the navigation that stays on every page until it is acted on or dismissed. */
export function RailNotice({ icon, title, detail, dismissLabel, onDismiss, children }: {
  icon: ReactNode;
  title: string;
  detail?: ReactNode;
  /** Names what dismissing hides, for screen readers; without onDismiss the notice can't be dismissed. */
  dismissLabel?: string;
  onDismiss?: () => void;
  /** The notice's action and what it reports, under the text. */
  children?: ReactNode;
}) {
  return (
    <div role="status" className="rail-notice">
      <span className="rail-notice-icon" aria-hidden="true">{icon}</span>
      <div className="rail-notice-text">
        <span className="rail-notice-title">{title}</span>
        {detail && <span className="rail-notice-detail">{detail}</span>}
      </div>
      {onDismiss && (
        <button type="button" className="rail-notice-dismiss" aria-label={dismissLabel} onClick={onDismiss}>
          <X size={14} aria-hidden="true" />
        </button>
      )}
      {children}
    </div>
  );
}
