import {
  Box,
  Database,
  Inbox,
  Mail,
  MemoryStick,
  Route,
  Search,
  Zap,
  type LucideIcon,
} from "lucide-react";

type ServiceKind = { label: string; icon: LucideIcon };

type Rule = ServiceKind & { match: RegExp };

const rules: Rule[] = [
  { match: /memcache/, label: "Cache", icon: MemoryStick },
  { match: /redis/, label: "Cache", icon: Zap },
  { match: /mysql|mariadb|postgres|mongo/, label: "Database", icon: Database },
  { match: /traefik|nginx|caddy|haproxy/, label: "Proxy", icon: Route },
  { match: /rabbit|kafka|nats|sqs/, label: "Queue", icon: Inbox },
  { match: /manticore|elastic|opensearch|solr/, label: "Search", icon: Search },
  { match: /mailpit|mailhog|smtp|mail/, label: "Mail", icon: Mail },
];

export function serviceKind(service: { name: string; image: string }): ServiceKind {
  const image = service.image.toLowerCase();
  const name = service.name.toLowerCase();
  const rule = rules.find((r) => r.match.test(image)) ?? rules.find((r) => r.match.test(name));
  if (rule) return { label: rule.label, icon: rule.icon };
  return { label: "Service", icon: Box };
}
