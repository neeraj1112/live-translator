"use client";

import { useSearchParams } from "next/navigation";
import { useSession } from "@/hooks/useSession";
import CallScreen from "./CallScreen";
import SetupCard from "./SetupCard";
import TopBar from "./TopBar";

export default function App() {
  const search = useSearchParams().toString();
  const { state, session } = useSession(search);
  return (
    <>
      <TopBar status={state.status} />
      <main>
        {state.screen === "setup" || !state.me ? (
          <SetupCard state={state} session={session} />
        ) : (
          <CallScreen state={state} me={state.me} session={session} />
        )}
      </main>
    </>
  );
}
