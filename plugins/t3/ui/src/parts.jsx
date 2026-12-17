import { Button } from "/sdk/bandstand/button.js";

export const modelKey = (m) => `${m.providerInstanceId}|${m.model}`;

// T3 Code's indigo with white text. The border and offset shadow come from the
// app's own primary buttons, so it sits alongside them.
const t3Primary = "h-8 px-3 text-white bg-[#2b3190] hover:bg-[#363ca6] focus-visible:ring-[#9aa3ff]";

export function T3Button({ className = "", ...props }) {
  return <Button className={`${t3Primary} ${className}`} {...props} />;
}
