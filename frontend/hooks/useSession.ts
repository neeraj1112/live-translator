"use client";

import { useCallback, useEffect, useState, useSyncExternalStore } from "react";
import { INITIAL_STATE, Session, type SessionState } from "@/lib/session";

const noopUnsubscribe = () => undefined;

/**
 * One Session per tab, created on the client only. The controller's constructor has no side
 * effects; init() attaches to the page in an effect and dispose() detaches on unmount, so
 * StrictMode's mount/unmount/mount in development is harmless.
 */
export function useSession(search: string): { state: SessionState; session: Session | null } {
  const [session] = useState<Session | null>(() => (typeof window !== "undefined" ? new Session(search) : null));

  useEffect(() => {
    if (!session) return;
    session.init();
    return () => session.dispose();
  }, [session]);

  const subscribe = useCallback((cb: () => void) => (session ? session.subscribe(cb) : noopUnsubscribe), [session]);
  const getSnapshot = useCallback(() => (session ? session.getState() : INITIAL_STATE), [session]);
  const getServerSnapshot = useCallback(() => INITIAL_STATE, []);
  const state = useSyncExternalStore(subscribe, getSnapshot, getServerSnapshot);

  return { state, session };
}
