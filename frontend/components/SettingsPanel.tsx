import type { Settings } from "@/lib/session";

export default function SettingsPanel({
  settings,
  onChange,
  engineLabel,
  voiceText,
  provider,
}: {
  settings: Settings;
  onChange: <K extends keyof Settings>(key: K, value: Settings[K]) => void;
  engineLabel: string;
  voiceText: string;
  provider: string;
}) {
  return (
    <div id="settings" className="panel">
      <label className="toggle">
        <input type="checkbox" checked={settings.speak} onChange={(e) => onChange("speak", e.target.checked)} /> Speak what others
        say, in my language
      </label>
      <label className="toggle">
        <input type="checkbox" checked={settings.speakOut} onChange={(e) => onChange("speakOut", e.target.checked)} /> Speak my own
        translation out loud (feedback; auto-muted when a tab on this PC speaks it)
      </label>
      <label className="toggle">
        <input type="checkbox" checked={settings.liveCaptions} onChange={(e) => onChange("liveCaptions", e.target.checked)} />{" "}
        Translate while I speak (off = only the finished sentence, fewer requests)
      </label>
      <label className="toggle">
        <input
          type="checkbox"
          checked={settings.pauseMicWhileSpeaking}
          onChange={(e) => onChange("pauseMicWhileSpeaking", e.target.checked)}
        />{" "}
        Turn the mic off while a voice plays (slower restart; use it if the mic keeps hearing the speaker)
      </label>
      <div className="meta-line">
        <span>{engineLabel}</span>
        <span>{voiceText}</span>
        <span>{provider}</span>
      </div>
    </div>
  );
}
