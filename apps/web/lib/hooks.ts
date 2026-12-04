"use client";
import { useCallback, useEffect, useRef, useState } from "react";
import { ApiError } from "./api";

export function isDemo(): boolean {
  return typeof window !== "undefined" && new URLSearchParams(window.location.search).get("demo") === "1";
}

/** Polls fetcher every intervalMs; keeps last known data on failure. */
export function usePoll<T>(fetcher: () => Promise<T>, demo: T | null, intervalMs = 3000) {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState<ApiError | null>(null);
  const [loaded, setLoaded] = useState(false);
  const ref = useRef(fetcher);
  ref.current = fetcher;
  const demoRef = useRef(demo);
  demoRef.current = demo;
  const refresh = useCallback(async () => {
    if (isDemo() && demoRef.current !== null) { setData(demoRef.current); setError(null); setLoaded(true); return; }
    try {
      setData(await ref.current()); setError(null);
    } catch (e) {
      setError(e instanceof ApiError ? e : new ApiError(0, { error: "UNREACHABLE", message: String(e) }));
    } finally { setLoaded(true); }
  }, []);
  useEffect(() => {
    void refresh();
    const t = setInterval(() => { if (!document.hidden) void refresh(); }, intervalMs);
    return () => clearInterval(t);
  }, [refresh, intervalMs]);
  return { data, error, loaded, refresh };
}

/** Mutation with pending state; Idempotency-Key is reused when retrying the same request after failure. */
// crypto.randomUUID exists only on secure origins (HTTPS/localhost); the demo runs on plain HTTP.
function newKey(): string {
  if (typeof crypto.randomUUID === "function") return crypto.randomUUID();
  const b = crypto.getRandomValues(new Uint8Array(16));
  b[6] = (b[6]! & 0x0f) | 0x40; b[8] = (b[8]! & 0x3f) | 0x80;
  const h = Array.from(b, (x) => x.toString(16).padStart(2, "0")).join("");
  return `${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20)}`;
}

export function useMutation<A, R>(fn: (arg: A, key: string) => Promise<R>, onDone?: (r: R) => void) {
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);
  const [result, setResult] = useState<R | null>(null);
  const keyRef = useRef<{ sig: string; key: string } | null>(null);
  const run = useCallback(async (arg: A) => {
    const sig = JSON.stringify(arg) ?? "";
    if (!keyRef.current || keyRef.current.sig !== sig) keyRef.current = { sig, key: newKey() };
    setPending(true); setError(null);
    try {
      const r = await fn(arg, keyRef.current.key);
      keyRef.current = null; // success: next click is a new operation
      setResult(r); onDone?.(r);
    } catch (e) {
      setError(e instanceof ApiError ? e : new ApiError(0, { error: "UNREACHABLE", message: String(e) }));
    } finally { setPending(false); }
  }, [fn, onDone]);
  return { run, pending, error, result };
}
