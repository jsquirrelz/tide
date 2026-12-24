import { useEffect, useState } from "react";
import type { ProjectDetail } from "../lib/api";
import { type ProjectScope } from "./identity";
import { mergeScopeInventory, type ScopeInventory, adaptProject, type WorkbenchReadModel } from "./readModel";

export type ProjectSnapshot = {
  scope: ProjectScope;
  source: string;
  fetchedAt?: number;
  data?: WorkbenchReadModel;
  state: "loading" | "current" | "error";
  error?: string;
};

class ProjectIdentityChanged extends Error {}

/**
 * One snapshot owner for every following pane; late replies cannot cross scopes.
 * A failed poll keeps the run's last snapshot beside the error, so panes stay
 * mounted (log buffers, follow and scroll state survive a transient outage). A
 * replaced run never keeps the previous run's data.
 */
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
          throw new ProjectIdentityChanged("Project identity changed; select the current run from the Project browser");
        }
        const model = adaptProject(detail);
        if (!active) return;
        const inventoryResponse = await fetch(`/api/v1/projects/${encodeURIComponent(requested.name)}/scopes?${new URLSearchParams({ namespace: requested.namespace, projectUid: requested.uid })}`, { signal: controller.signal });
        if (!inventoryResponse.ok) throw new Error(`Scope inventory failed (HTTP ${inventoryResponse.status})`);
        const inventory = await inventoryResponse.json() as ScopeInventory;
        publish({ scope: requested, source, state: "current", fetchedAt: Date.now(), data: mergeScopeInventory(model, inventory) });
      } catch (error) {
        if (controller.signal.aborted || !active) return;
        const message = error instanceof Error ? error.message : String(error);
        const keep = !(error instanceof ProjectIdentityChanged);
        setResult(previous => {
          const last = keep && previous?.identity === identity ? previous.snapshot : undefined;
          return { identity, snapshot: { scope: requested, source, state: "error", error: message, ...(last?.data ? { data: last.data, fetchedAt: last.fetchedAt } : {}) } };
        });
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
