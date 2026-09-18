import type { Session, SessionState } from "@/lib/session";
import LangOptions from "./LangOptions";

export default function SetupCard({ state, session }: { state: SessionState; session: Session | null }) {
  const { setup, langs, ready, setupNote } = state;
  return (
    <section className="setup">
      <div className="setup-card">
        <h1>Start a session</h1>
        <p className="sub">Speak your language. Everyone else reads and hears theirs.</p>
        <div className="grid2">
          <label className="field">
            Room
            <input value={setup.room} autoComplete="off" onChange={(e) => session?.setSetup({ room: e.target.value })} />
          </label>
          <label className="field">
            Your name
            <input
              value={setup.name}
              placeholder="Your name"
              autoComplete="off"
              onChange={(e) => session?.setSetup({ name: e.target.value })}
            />
          </label>
          <label className="field">
            I speak
            <select value={setup.lang} onChange={(e) => session?.setSetup({ lang: e.target.value })}>
              <LangOptions langs={langs} />
            </select>
          </label>
          <label className="field">
            Other side speaks
            <select value={setup.partner} onChange={(e) => session?.setSetup({ partner: e.target.value })}>
              <LangOptions langs={langs} />
            </select>
          </label>
        </div>
        {setupNote && <div className="alert info">{setupNote}</div>}
        {state.warn && <div className="alert warn">{state.warn}</div>}
        <button className="btn primary big" disabled={!ready} onClick={() => session?.join(true)}>
          Join room
        </button>
        <ul className="features">
          <li>26 languages, auto-detected</li>
          <li>Live captions, voice on final text</li>
          <li>Runs next to Google Meet, Teams, Zoom</li>
          <li>Nothing to install</li>
        </ul>
        <p className="hint">
          Both languages can be changed after joining. &quot;Other side speaks&quot; is used while you are alone in the room; with
          others present, your words go to each of their languages. Chrome or Edge for the microphone, typing works everywhere.
          Use a headset on real calls.
        </p>
      </div>
    </section>
  );
}
