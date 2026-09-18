import { useState } from "react";

export default function Dock({
  micOn,
  live,
  log,
  onMic,
  onSend,
}: {
  micOn: boolean;
  live: string;
  log: string;
  onMic: () => void;
  onSend: (text: string) => void;
}) {
  const [text, setText] = useState("");
  return (
    <div className="dock">
      <div className="live">{live}</div>
      <div className="log">{log}</div>
      <div className="controls">
        <button id="mic" className={micOn ? "micbtn on" : "micbtn"} aria-pressed={micOn} title="Toggle microphone" onClick={onMic}>
          <span className="mic-icon">🎤</span>
          <span className="mic-label">{micOn ? "Listening… tap to stop" : "Mic off"}</span>
        </button>
        <form
          className="typebar"
          onSubmit={(e) => {
            e.preventDefault();
            const t = text.trim();
            if (t) {
              onSend(t);
              setText("");
            }
          }}
        >
          <input value={text} placeholder="Type in any language…" autoComplete="off" onChange={(e) => setText(e.target.value)} />
          <button type="submit" className="btn primary">
            Send
          </button>
        </form>
      </div>
    </div>
  );
}
