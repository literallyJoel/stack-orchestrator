import { onEvent } from "@/lib/host";
import { toast } from "sonner";
import { Tone } from "@/lib/api";

export function listenForAgentEvents(): () => void {
  const offs = [
    onEvent("mcp:notify", (ev) => {
      if (ev.data.tone === Tone.ToneError) toast.error(ev.data.message);
      else if (ev.data.tone === Tone.ToneSuccess) toast.success(ev.data.message);
      else toast(ev.data.message);
    }),
    onEvent("mcp:review", (ev) => {
      toast.info(`Ready for review: ${ev.data.overlay}`, { description: ev.data.summary, duration: Infinity });
    }),
  ];
  return () => offs.forEach((off) => off());
}
