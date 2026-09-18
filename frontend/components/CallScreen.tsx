import type { Session, SessionState } from "@/lib/session";
import type { Me } from "@/lib/types";
import Dock from "./Dock";
import InvitePanel from "./InvitePanel";
import LangOptions from "./LangOptions";
import MessageCard from "./MessageCard";
import ParticipantChips from "./ParticipantChips";
import SettingsPanel from "./SettingsPanel";

export default function CallScreen({ state, me, session }: { state: SessionState; me: Me; session: Session | null }) {
  return (
    <section className="call">
      <div className="call-head">
        <div className="room-info">
          <span className="room-name">{state.roomName}</span>
          <div className="langbar">
            <select
              className="mini-select"
              title="The language you speak"
              value={me.lang}
              onChange={(e) => session?.applyLangChange(e.target.value, me.partner)}
            >
              <LangOptions langs={state.langs} />
            </select>
            <span className="swap" title="translated both ways">
              ⇄
            </span>
            <select
              className="mini-select"
              title="Language used for the other side while you are alone in the room"
              value={me.partner}
              onChange={(e) => session?.applyLangChange(me.lang, e.target.value)}
            >
              <LangOptions langs={state.langs} />
            </select>
          </div>
          <ParticipantChips participants={state.participants} myId={state.myId} localTabIds={state.localTabIds} langs={state.langs} />
        </div>
        <div className="head-actions">
          <button
            className="btn ghost small"
            aria-expanded={state.panel === "invite"}
            aria-controls="invite"
            onClick={() => session?.togglePanel("invite")}
          >
            🔗 Invite
          </button>
          <button className="btn ghost small" title="Play a test sentence in both languages" onClick={() => void session?.testVoices()}>
            🔊 Test voices
          </button>
          <button
            className="btn ghost small"
            aria-expanded={state.panel === "settings"}
            aria-controls="settings"
            onClick={() => session?.togglePanel("settings")}
          >
            ⚙ Settings
          </button>
        </div>
      </div>

      {state.panel === "invite" && <InvitePanel me={me} langs={state.langs} inviteBases={state.inviteBases} />}
      {state.panel === "settings" && (
        <SettingsPanel
          settings={state.settings}
          onChange={(key, value) => session?.setSetting(key, value)}
          engineLabel={state.engineLabel}
          voiceText={state.voiceText}
          provider={state.provider}
        />
      )}

      {state.soundBanner && (
        <div className="banner">
          <button className="btn primary small" onClick={() => void session?.testVoices()}>
            🔊 Enable sound
          </button>
          <span>Browsers block audio until you click once in this tab. This also plays a test sentence in both languages.</span>
        </div>
      )}
      {state.langWarn && <div className="alert info">{state.langWarn}</div>}
      {state.warn && <div className="alert warn">{state.warn}</div>}

      <div id="feed" className="feed">
        {state.messages.length === 0 && (
          <div className="empty">
            Turn the mic on or type below. Your words appear here with their translation; the other side sees and hears theirs.
          </div>
        )}
        {state.messages.map((m) => (
          <MessageCard
            key={m.id}
            item={m}
            myLang={me.lang}
            langs={state.langs}
            onReplay={(text, lang) => session?.speak(text, lang, { force: true })}
          />
        ))}
      </div>

      <Dock
        micOn={state.micOn}
        live={state.live}
        log={state.log}
        onMic={() => session?.toggleMic()}
        onSend={(text) => session?.sendUtterance(text, null, true)}
      />
    </section>
  );
}
