import { useEffect, useState } from "react";
import type { DashboardConfig, ProjectDetail } from "../lib/api";
import PhoenixTraceLink from "../components/PhoenixTraceLink";
import type { WorkbenchScope } from "./readModel";

export default function TelemetryPane({ root, selected }: { root: WorkbenchScope; selected: WorkbenchScope }) {
  const [config, setConfig] = useState<DashboardConfig>();
  const [error, setError] = useState<string>();
  const [refresh, setRefresh] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    setConfig(undefined); setError(undefined);
    void fetch("/api/v1/config", { signal: controller.signal }).then(async response => {
      if (!response.ok) throw new Error(`Telemetry configuration unavailable (HTTP ${response.status})`);
      const value = await response.json() as DashboardConfig;
      if (!controller.signal.aborted) setConfig(value);
    }).catch(error => { if (!controller.signal.aborted) setError(String(error)); });
    return () => controller.abort();
  }, [refresh]);
  const project = root.source as ProjectDetail;
  const span = "traceSpanId" in selected.source ? selected.source.traceSpanId : undefined;
  const recorded = typeof span === "string" && /^[0-9a-f]{16}$/i.test(span) && !/^0+$/.test(span);
  let baseURL = "";
  try { const url = new URL(config?.phoenixBaseURL ?? ""); if (["https:", "http:"].includes(url.protocol)) baseURL = url.href; } catch { /* Unconfigured or invalid external URL. */ }
  return <>
    <h3>Telemetry · {selected.title}</h3>
    <button onClick={() => setRefresh(value => value + 1)}>Refresh configuration</button>
    {error ? <p role="status">{error}</p> : !config ? <p>Loading telemetry configuration…</p> : <>
      <dl><dt>Metrics collection</dt><dd>{config.telemetryEnabled === true ? "Enabled in dashboard configuration" : config.telemetryEnabled === false ? "Disabled in dashboard configuration" : "Configuration unavailable"}</dd><dt>Trace destination</dt><dd>{baseURL || "Not configured with a valid HTTP URL"}</dd><dt>Scope span</dt><dd>{recorded ? span : "No recorded span for this scope"}</dd></dl>
      {baseURL && recorded && <PhoenixTraceLink baseURL={baseURL} traceId={project.traceId ?? ""} spanId={span} edge="top" />}
      <p className="tide-muted">A recorded span identifies this scope. Destination availability and retained trace contents are determined by the external telemetry service.</p>
      <p className="tide-muted">Metrics charts with attribution to this exact Project UID are unavailable here. Configuration and trace links do not establish execution, cost, or acceptance evidence.</p>
    </>}
  </>;
}
