import { serviceKind } from "@/lib/serviceKind";
import type { ServiceView } from "@/lib/api";

export function ServiceIcon({ service }: { service: ServiceView }) {
  const { icon: Icon, label } = serviceKind(service);
  return (
    <span
      role="img"
      aria-label={label}
      title={label}
      className="service-icon"
      data-kind={label}
    >
      <Icon className="size-5" aria-hidden="true" />
    </span>
  );
}
