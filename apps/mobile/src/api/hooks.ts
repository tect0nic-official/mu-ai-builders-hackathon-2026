import { useCallback, useEffect, useRef, useState } from "react";
import { asApiError, type ApiError } from "./client";
import { newIdempotencyKey } from "../utils/idempotency";

export interface PollResult<T> {
  data: T | null;
  error: ApiError | null;
  loaded: boolean;
  lastUpdated: number | null;
  refresh: () => Promise<void>;
}

/** Polls on an interval and keeps the last successful data when a request fails. */
export function usePoll<T>(fetcher: () => Promise<T>, intervalMs = 3000): PollResult<T> {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState<ApiError | null>(null);
  const [loaded, setLoaded] = useState(false);
  const [lastUpdated, setLastUpdated] = useState<number | null>(null);
  const fetcherRef = useRef(fetcher);
  fetcherRef.current = fetcher;
  const mountedRef = useRef(true);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  const refresh = useCallback(async () => {
    try {
      const next = await fetcherRef.current();
      if (!mountedRef.current) return;
      setData(next);
      setError(null);
      setLastUpdated(Date.now());
    } catch (caught) {
      if (!mountedRef.current) return;
      setError(asApiError(caught));
    } finally {
      if (mountedRef.current) setLoaded(true);
    }
  }, []);

  useEffect(() => {
    void refresh();
    const timer = setInterval(() => {
      void refresh();
    }, intervalMs);
    return () => clearInterval(timer);
  }, [refresh, intervalMs]);

  return { data, error, loaded, lastUpdated, refresh };
}

export interface MutationResult<A, R> {
  run: (arg: A) => Promise<void>;
  pending: boolean;
  error: ApiError | null;
  result: R | null;
  replayed: boolean;
  reset: () => void;
}

/**
 * Mutation helper. The Idempotency-Key is generated on the first tap and reused when
 * the same request (same arguments) is retried after a failure.
 */
export function useMutation<A, R>(
  fn: (arg: A, key: string) => Promise<R>,
  onDone?: (result: R) => void
): MutationResult<A, R> {
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);
  const [result, setResult] = useState<R | null>(null);
  const [replayed, setReplayed] = useState(false);
  const keyRef = useRef<{ signature: string; key: string } | null>(null);
  const fnRef = useRef(fn);
  fnRef.current = fn;
  const doneRef = useRef(onDone);
  doneRef.current = onDone;

  const run = useCallback(async (arg: A) => {
    const signature = JSON.stringify(arg) ?? "";
    if (!keyRef.current || keyRef.current.signature !== signature) {
      keyRef.current = { signature, key: newIdempotencyKey() };
    }
    const key = keyRef.current.key;
    setPending(true);
    setError(null);
    try {
      const next = await fnRef.current(arg, key);
      keyRef.current = null;
      const replayFlag = typeof next === "object" && next !== null && "replayed" in next
        ? Boolean((next as { replayed?: boolean }).replayed)
        : false;
      setReplayed(replayFlag);
      setResult(next);
      doneRef.current?.(next);
    } catch (caught) {
      setError(asApiError(caught));
    } finally {
      setPending(false);
    }
  }, []);

  const reset = useCallback(() => {
    keyRef.current = null;
    setError(null);
    setResult(null);
    setReplayed(false);
  }, []);

  return { run, pending, error, result, replayed, reset };
}
