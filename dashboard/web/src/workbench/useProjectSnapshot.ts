import { useEffect, useState } from "react";
import type { ProjectDetail } from "../lib/api";
import { type ProjectScope } from "./identity";
import { mergeScopeInventory, type ScopeInventory, adaptProject, type WorkbenchReadModel } from "./legacy";

export type ProjectSnapshot = {
  scope: ProjectScope;
  source: string;
  fetchedAt?: number;
  data?: WorkbenchReadModel;
  state: "loading" | "current" | "error";
  error?: string;
};

/** One snapshot owner for every following pane; late replies cannot cross scopes. */
export function useProjectSnapshot(scope: ProjectScope | null, refresh: number): ProjectSnapshot | null {
  const identity = scope ? JSON.stringify([scope.namespace, scope.name, scope.uid]) : "";
  const [result, setResult] = useState<{ identity: string; snapshot: ProjectSnapshot } | null>(null);
  const source = scope ? `/api/v1/projects/${encodeURIComponent(scope.name)}?namespace=${encodeURIComponent(scope.namespace)}` : "";

  useEffect(() => {
    if (!scope) return;
    const requested = scope;
    const controller = new AbortController();
    let active = true;
    let timer: ReturnType<typeof setTimeout>;
    const publish = (snapshot: ProjectSnapshot) => { if (active) setResult({ identity, snapshot }); };
    async function read() {
      try {
        const response = await fetch(source, { signal: controller.signal });
        if (!response.ok) throw new Error(`Project snapshot failed (HTTP ${response.status})`);
        const detail = await response.json() as ProjectDetail;
        if (detail.uid !== requested.uid || detail.namespace !== requested.namespace || detail.name !== requested.name) {
          throw new Error("Project identity changed; select the current run from the Project browser");
        }
        if (!active) return;
        const inventoryResponse = await fetch(`/api/v1/projects/${encodeURIComponent(requested.name)}/scopes?${new URLSearchParams({ namespace: requested.namespace, projectUid: requested.uid })}`, { signal: controller.signal });
        if (!inventoryResponse.ok) throw new Error(`Scope inventory failed (HTTP ${inventoryResponse.status})`);
        const inventory = await inventoryResponse.json() as ScopeInventory;
        publish({ scope: requested, source, state: "current", fetchedAt: Date.now(), data: mergeScopeInventory(adaptProject(detail), inventory) });
      } catch (error) {
        if (!controller.signal.aborted) publish({ scope: requested, source, state: "error", error: error instanceof Error ? error.message : String(error) });
      } finally {
        if (active) timer = setTimeout(read, 5000);
      }
    }
    void read();
    return () => { active = false; controller.abort(); clearTimeout(timer); };
    // Stable serialized identity avoids restarting on equivalent caller objects.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [identity, source, refresh]);

  if (!scope) return null;
  if (result?.identity !== identity) return { scope, source, state: "loading" };
  return result.snapshot;
}
