import type { ReactNode } from "react";

// Numbers, dates, amounts are the highest business risk in interpretation: highlight them.
const NUMBER_RE = /(\d[\d,.:%]*)/g;

export function highlightNumbers(text: string): ReactNode[] {
  const s = String(text ?? "");
  const out: ReactNode[] = [];
  let last = 0;
  let n = 0;
  for (const m of s.matchAll(NUMBER_RE)) {
    const start = m.index ?? 0;
    if (start > last) out.push(s.slice(last, start));
    out.push(<mark key={n++}>{m[0]}</mark>);
    last = start + m[0].length;
  }
  if (last < s.length) out.push(s.slice(last));
  return out;
}
