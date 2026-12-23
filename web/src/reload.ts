import { useEffect, useRef } from 'preact/hooks'

/**
 * Wraps a load so calls never overlap: calls made while one is running lead to
 * one more run after it. Every result is used, however fast updates arrive.
 */
export function serial(load: () => Promise<void>): () => Promise<void> {
  let running: Promise<void> | null = null
  let again = false
  const loop = async () => {
    try {
      do { again = false; await load() } while (again)
    } finally { running = null }
  }
  return () => {
    if (running) { again = true; return running }
    return running = loop()
  }
}

/** Runs load on mount and whenever version changes, one at a time. */
export function useReload(load: () => Promise<void>, version: number): () => Promise<void> {
  const latest = useRef(load)
  latest.current = load
  const run = useRef<(() => Promise<void>) | null>(null)
  run.current ??= serial(() => latest.current())
  useEffect(() => { run.current!() }, [version])
  return run.current
}
