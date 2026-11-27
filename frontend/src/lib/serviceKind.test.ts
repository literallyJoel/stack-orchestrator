import { describe, expect, it } from "vitest";
import { Box, Database, Inbox, MemoryStick, Route, Zap } from "lucide-react";
import { serviceKind } from "./serviceKind";

const svc = (name: string, image = "") => ({ name, image });

describe("serviceKind", () => {
  it("detects databases from the image", () => {
    expect(serviceKind(svc("db", "mysql:8.0")).icon).toBe(Database);
    expect(serviceKind(svc("store", "postgres:16")).icon).toBe(Database);
  });

  it("tells cache engines apart", () => {
    expect(serviceKind(svc("cache", "redis:7")).icon).toBe(Zap);
    expect(serviceKind(svc("mc", "memcached:1")).icon).toBe(MemoryStick);
  });

  it("detects proxies, queues and searches", () => {
    expect(serviceKind(svc("edge", "traefik:v3")).icon).toBe(Route);
    expect(serviceKind(svc("bus", "rabbitmq:3")).icon).toBe(Inbox);
  });

  it("falls back to the service name when the image says nothing", () => {
    expect(serviceKind(svc("redis", "")).icon).toBe(Zap);
  });

  it("uses a generic icon when nothing matches", () => {
    expect(serviceKind(svc("worker", "acme/worker:1")).icon).toBe(Box);
  });
});
