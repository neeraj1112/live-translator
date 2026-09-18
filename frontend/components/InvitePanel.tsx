import { useRef, useState } from "react";
import { langName } from "@/lib/lang";
import type { InviteBase, LanguageTable, Me } from "@/lib/types";

// The other side needs a URL that is reachable for them (public tunnel or LAN https) and that
// already carries this room and their language. The server supplies the bases.
function inviteUrlFor(base: string, me: Me): string {
  try {
    const u = new URL(base);
    u.pathname = "/";
    u.search = new URLSearchParams({ room: me.room, name: "Client", lang: me.partner, partner: me.lang, autojoin: "1" }).toString();
    return u.toString();
  } catch {
    return base;
  }
}

function kindLabel(kind: string): string {
  return kind === "public" ? "public link" : kind === "lan" ? "same wifi" : kind;
}

export default function InvitePanel({ me, langs, inviteBases }: { me: Me; langs: LanguageTable; inviteBases: InviteBase[] }) {
  const origin = typeof window !== "undefined" ? window.location.origin : "";
  const bases = inviteBases.slice();
  if (origin && !bases.some((b) => b.url === origin)) bases.push({ kind: "this address", url: origin });
  const hasPublic = inviteBases.some((b) => b.kind === "public");
  return (
    <div id="invite" className="panel">
      <div className="panel-title">Send this to the other side</div>
      <p className="panel-sub">
        They open it next to the meeting (Google Meet, Teams, Zoom), pick nothing, and are already in this room speaking{" "}
        <b>{langName(langs, me.partner)}</b>. Change &quot;other side&quot; above to change the link.
      </p>
      <div className="invite-list">
        {bases.map((b) => (
          <InviteRow key={`${b.kind}|${b.url}`} base={b} url={inviteUrlFor(b.url, me)} />
        ))}
        {!hasPublic && (
          <div className="invite-note">
            No public link: start the tunnel on the server (see the backend README) for a link that works outside this network.
          </div>
        )}
      </div>
    </div>
  );
}

function InviteRow({ base, url }: { base: InviteBase; url: string }) {
  const [buttonText, setButtonText] = useState("Copy");
  const inputRef = useRef<HTMLInputElement>(null);

  async function copy() {
    let ok = false;
    try {
      await navigator.clipboard.writeText(url);
      ok = true;
    } catch {
      ok = false;
    }
    setButtonText(ok ? "Copied" : "Select it");
    if (!ok) inputRef.current?.select();
    window.setTimeout(() => setButtonText("Copy"), 1800);
  }

  const showAge = base.kind === "public" && (base.ageMin ?? 0) > 0;
  return (
    <div className="invite-row">
      <span className="kind">{kindLabel(base.kind)}</span>
      <input ref={inputRef} readOnly value={url} />
      <button className="btn small copy" onClick={() => void copy()}>
        {buttonText}
      </button>
      {showAge && <span className="invite-note">tunnel started {base.ageMin} min ago</span>}
    </div>
  );
}
