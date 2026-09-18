import { useEffect, useRef, type ReactNode } from "react";
import { label, langName } from "@/lib/lang";
import type { ChatMessage, LanguageTable } from "@/lib/types";
import { highlightNumbers } from "./Highlight";

type Replay = (text: string, lang: string) => void;

function TransLine({
  lang,
  text,
  sent,
  langs,
  onReplay,
}: {
  lang: string;
  text: string;
  /** "sent" style: an outgoing translation, smaller and tagged. */
  sent: boolean;
  langs: LanguageTable;
  onReplay: Replay;
}) {
  return (
    <div className={sent ? "trans sent" : "trans"}>
      <span className="lang" title={langName(langs, lang)}>
        {label(lang)}
      </span>
      <span className="txt">{highlightNumbers(text)}</span>
      <button className="replay" title="play" onClick={() => onReplay(text, lang)}>
        🔊
      </button>
      {sent && <span className="sent-tag">▶ sent</span>}
    </div>
  );
}

function latencyText(m: ChatMessage): string {
  if (m.ms === null) return "";
  return (
    (m.isFinal ? "" : "live · ") +
    `translate ${m.ms} ms` +
    (m.roundTripMs ? ` · round trip ${m.roundTripMs} ms` : "") +
    (m.provider ? ` · ${m.provider.split(" ")[0]}` : "")
  );
}

export default function MessageCard({
  item,
  myLang,
  langs,
  onReplay,
}: {
  item: ChatMessage;
  myLang: string;
  langs: LanguageTable;
  onReplay: Replay;
}) {
  const ref = useRef<HTMLDivElement>(null);
  // Every update to this card (pending -> live -> final) brings it into view, like a chat.
  useEffect(() => {
    ref.current?.scrollIntoView({ block: "end" });
  }, [item]);

  let body: ReactNode;
  if (item.pendingTargets) {
    body = <div className="trans muted">translating to {item.pendingTargets.map(label).join(", ")}…</div>;
  } else {
    const forMe = item.sourceLang !== myLang ? item.translations[myLang] : undefined;
    const others = Object.entries(item.translations).filter(([l]) => l !== myLang);
    const lines: ReactNode[] = [];
    if (forMe) lines.push(<TransLine key={myLang} lang={myLang} text={forMe} sent={false} langs={langs} onReplay={onReplay} />);
    if (!forMe || item.mine) {
      for (const [l, t] of others) {
        lines.push(<TransLine key={l} lang={l} text={t} sent={item.mine} langs={langs} onReplay={onReplay} />);
      }
    }
    if (item.error) {
      lines.push(
        item.retrying ? (
          <div key="err" className="trans muted">
            translation failed, retrying…
          </div>
        ) : (
          <div key="err" className="trans err">
            {item.error}
          </div>
        ),
      );
    }
    if (!lines.length) lines.push(<div key="none" className="trans muted">nothing to translate</div>);
    body = lines;
  }

  const cls = `msg ${item.mine ? "mine" : "theirs"}${item.isFinal ? "" : " live-msg"}`;
  return (
    <div ref={ref} id={`m-${item.id}`} className={cls}>
      <div className="meta">
        <b className="who">{item.from}</b> <span className="lang src">{label(item.sourceLang || item.declaredLang)}</span>{" "}
        <span className="lat">{latencyText(item)}</span>
      </div>
      <div className="orig">{highlightNumbers(item.original)}</div>
      <div className="trans-wrap">{body}</div>
    </div>
  );
}
