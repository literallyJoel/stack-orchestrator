export type UpdateRange = { plugin?: string; from: string; to: string; url: string };

type Entry = { scope?: string; subject: string; pr?: { number: string; url: string } };
type Section = { label: string; entries: Entry[] };

// Release bodies are text, never HTML. Only a matching GitHub PR is made clickable.
function plain(text: string) {
  return text
    .replace(/<!--[\s\S]*?-->/g, "")
    .replace(/^\s*(?:#{1,6}\s+|[-*+>]\s+|~~~.*$)/gm, "")
    .replace(/!?\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/[*`]|__|<\/?[\w-]+(?:\s[^>]*)?>/g, "")
    .trim();
}

function entry(line: string): Entry {
  const scope = line.match(/^\*\*([^*]+?):\*\*\s*/);
  let pr: Entry["pr"];
  const subject = line.slice(scope?.[0].length ?? 0)
    .replace(/\(?\[[\da-f]{7,40}\]\([^)]*\/commit\/[^)]*\)\)?/gi, "")
    .replace(/\(?\[#(\d+)\]\((https:\/\/github\.com\/[\w.-]+\/[\w.-]+\/pull\/\1)\)\)?/, (_, number, url) => {
      pr = { number, url };
      return "";
    });
  return { scope: scope?.[1], subject: plain(subject), pr };
}

/** A release-please changelog section, or readable text for other release formats. */
export function parseNotes(body: string): Section[] {
  const groups: Section[] = [];
  const fallback = () => {
    const text = plain(body);
    return text ? [{ label: "", entries: [{ subject: text }] }] : [];
  };
  for (const raw of body.split(/\r?\n/)) {
    const line = raw.trim();
    if (!line || /^## \[?v?\d+\./.test(line)) continue;
    if (line.startsWith("### ")) {
      const heading = plain(line.slice(4));
      const label = /breaking changes?/i.test(heading) ? "Breaking changes" : heading === "Bug Fixes" ? "Fixes" : heading;
      groups.push({ label, entries: [] });
      continue;
    }
    const group = groups[groups.length - 1];
    if (!group) return fallback();
    if (/^[-*] /.test(line)) group.entries.push(entry(line.slice(2)));
    else if (raw !== line && group.entries.length) group.entries[group.entries.length - 1].subject += " " + plain(line);
    else return fallback();
  }
  return groups.filter((group) => group.entries.length);
}
