import { initials, langName } from "@/lib/lang";
import type { LanguageTable, Participant } from "@/lib/types";

export default function ParticipantChips({
  participants,
  myId,
  localTabIds,
  langs,
}: {
  participants: Participant[];
  myId: string | null;
  localTabIds: string[];
  langs: LanguageTable;
}) {
  const local = new Set(localTabIds);
  return (
    <div className="chips">
      {participants.map((x) => {
        const isMe = x.id === myId;
        return (
          <span key={x.id} className={isMe ? "chip me" : "chip"} title={`${x.name} speaks ${langName(langs, x.lang)}`}>
            <span className="avatar">{initials(x.name)}</span>
            {x.name}{" "}
            <b>{langName(langs, x.lang)}</b>
            {!isMe && local.has(x.id) && <span className="local">this PC</span>}
          </span>
        );
      })}
    </div>
  );
}
