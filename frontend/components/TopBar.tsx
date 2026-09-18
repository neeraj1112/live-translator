import type { StatusClass } from "@/lib/session";

export default function TopBar({ status }: { status: { text: string; cls: StatusClass } }) {
  return (
    <header className="topbar">
      <div className="brand">
        <span className="logo">⇄</span>
        <span>Live Translator</span>
        <span className="tag">beta</span>
      </div>
      <div className={status.cls ? `status ${status.cls}` : "status"}>
        <i className="dot" />
        <span>{status.text}</span>
      </div>
    </header>
  );
}
