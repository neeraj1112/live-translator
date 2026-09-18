import type { LanguageTable } from "@/lib/types";

/** Language dropdown contents, grouped the way the server groups them. */
export default function LangOptions({ langs }: { langs: LanguageTable }) {
  const codes = Object.keys(langs);
  if (!codes.length) return <option>loading…</option>;
  const groups = new Map<string, string[]>();
  for (const code of codes) {
    const g = langs[code].group;
    const list = groups.get(g);
    if (list) list.push(code);
    else groups.set(g, [code]);
  }
  return (
    <>
      {[...groups.entries()].map(([group, list]) => (
        <optgroup key={group} label={group}>
          {list.map((c) => (
            <option key={c} value={c}>
              {`${langs[c].name} (${c})`}
            </option>
          ))}
        </optgroup>
      ))}
    </>
  );
}
