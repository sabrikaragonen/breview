import { useCallback, useState } from "react";

export function readStorage(key: string): string | null {
  try {
    return window.localStorage.getItem(key);
  } catch {
    return null;
  }
}

export function writeStorage(key: string, value: string): void {
  try {
    window.localStorage.setItem(key, value);
  } catch {
    /* storage unavailable (private mode, quota); the UI keeps working without persistence */
  }
}

/** useState persisted to localStorage as JSON; every access is guarded. */
export function useStoredState<T>(key: string, initial: T, validate?: (v: unknown) => v is T): [T, (v: T) => void] {
  const [value, setValue] = useState<T>(() => {
    const raw = readStorage(key);
    if (raw === null) return initial;
    try {
      const parsed: unknown = JSON.parse(raw);
      if (validate ? validate(parsed) : true) return parsed as T;
    } catch {
      /* fall through */
    }
    return initial;
  });
  const set = useCallback(
    (v: T) => {
      setValue(v);
      writeStorage(key, JSON.stringify(v));
    },
    [key],
  );
  return [value, set];
}

export function removeStorage(key: string): void {
  try {
    window.localStorage.removeItem(key);
  } catch {
    /* see writeStorage */
  }
}
