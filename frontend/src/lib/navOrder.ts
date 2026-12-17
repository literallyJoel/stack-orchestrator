import { useState } from "react";
import { applyOrder, moveKey } from "./order";
import { readJSONPreference, stringList, writePreference } from "./preferences";

// This preference spans servers. Retain slots for plugins absent on this one.
export const navOrderKey = "orchestrator:nav-order";

export function useNavOrder(defaults: string[]) {
  const [saved, setSaved] = useState(() => stringList(readJSONPreference(navOrderKey)));
  const order = applyOrder(defaults, saved);

  const moveTo = (key: string, index: number) => {
    const next = moveKey(defaults, saved, key, index);
    setSaved(next);
    writePreference(navOrderKey, JSON.stringify(next));
  };
  const reset = () => {
    setSaved([]);
    writePreference(navOrderKey, null);
  };
  const custom = order.some((key, i) => key !== defaults[i]);
  return { order, moveTo, reset, custom };
}
