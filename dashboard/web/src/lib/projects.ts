/*
 * projects.ts (plan 04-17)
 *
 *   `useProjects(namespace?)` — wraps the existing `fetchProjects()` helper
 *   in lib/api.ts with React state + a `refetch` callback. The list carries
 *   each run's state, so it is polled: a run that stops must show up without
 *   a manual refresh. A failed poll keeps the last list beside its error.
 *
 *   Re-renders on:
 *     - mount (initial fetch)
 *     - `namespace` change (re-fetch with the new filter)
 *     - `refetch()` call (bumps an internal tick that re-runs the effect)
 *     - each poll; `loading` covers only the first read after one of the above
 */
import { useCallback, useEffect, useState } from "react";

import { fetchProjects, type ProjectSummary } from "./api";

const pollInterval = 10_000;

export type ProjectsResult = {
  projects: ProjectSummary[];
  loading: boolean;
  error: Error | null;
  refetch: () => void;
};

export function useProjects(namespace?: string): ProjectsResult {
  const [projects, setProjects] = useState<ProjectSummary[]>([]);
  const [loading, setLoading] = useState<boolean>(true);
  const [error, setError] = useState<Error | null>(null);
  // Tick bumps on refetch() to retrigger the effect without depending on
  // the consumer providing a stable namespace value.
  const [tick, setTick] = useState(0);

  useEffect(() => {
    let cancelled = false;
    let timer: ReturnType<typeof setTimeout>;
    setLoading(true);
    setError(null);
    async function read() {
      try {
        const data = await fetchProjects(namespace);
        if (cancelled) return;
        setProjects(data);
        setError(null);
      } catch (err) {
        if (cancelled) return;
        setError(err instanceof Error ? err : new Error(String(err)));
      }
      setLoading(false);
      timer = setTimeout(read, pollInterval);
    }
    void read();
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [namespace, tick]);

  const refetch = useCallback(() => {
    setTick((t) => t + 1);
  }, []);

  return { projects, loading, error, refetch };
}
