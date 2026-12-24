import { selectionFromURL, selectionURL, resourceID, type WorkbenchSelection } from "./identity";
export const paneTypes = ["explorer", "workflow", "agents", "logs", "activity", "budget", "evidence", "deliverables", "settings", "telemetry"] as const;
export type PaneType = typeof paneTypes[number];
export type Pane = { id: string; type: PaneType; hidden: boolean; pin?: WorkbenchSelection };
export type DockState = { version: 1; panes: Pane[]; columns: [number, number, number]; top: number };
export const layoutKey = "tide.workbench.layout.v1";
export function preset(name = "Default", previous?: DockState): DockState {
  const types: PaneType[] = name === "Monitor" ? ["explorer", "agents", "budget", "workflow", "logs", "activity"] : name === "Debug" ? ["explorer", "workflow", "evidence", "agents", "logs", "activity"] : name === "Review" ? ["explorer", "workflow", "evidence", "budget", "deliverables", "activity"] : ["explorer", "workflow", "agents", "logs", "activity", "budget"];
  return { version: 1, panes: types.map((type, i) => ({ id: `pane-${i}`, type, hidden: false, ...(previous?.panes.find(p => p.id === `pane-${i}`)?.pin ? { pin: previous.panes.find(p => p.id === `pane-${i}`)!.pin } : {}) })), columns: [23, 45, 32], top: 56 };
}
export function parseLayout(value: unknown): DockState | null {
  if (!value || typeof value !== "object") return null;
  const v = value as DockState;
  if (v.version !== 1 || !Array.isArray(v.panes) || v.panes.length !== 6 || new Set(v.panes.map(p => p?.id)).size !== 6) return null;
  if (!v.panes.every(p => p && /^pane-[0-5]$/.test(p.id) && paneTypes.includes(p.type) && typeof p.hidden === "boolean") || v.panes.every(p => p.hidden)) return null;
  if (v.panes.some(p => p.pin !== undefined && !parsePin(p.pin))) return null;
  if (!Array.isArray(v.columns) || v.columns.length !== 3 || !v.columns.every(n => Number.isFinite(n) && n >= 18 && n <= 64) || Math.abs(v.columns.reduce((a, b) => a + b, 0) - 100) > .01) return null;
  if (!Number.isFinite(v.top) || v.top < 25 || v.top > 75) return null;
  return { version: 1, panes: v.panes.map(p => ({ id: p.id, type: p.type, hidden: p.hidden, ...(p.pin ? { pin: parsePin(p.pin)! } : {}) })), columns: [...v.columns], top: v.top };
}
export function loadLayout(): DockState {
  try { return parseLayout(JSON.parse(localStorage.getItem(layoutKey) ?? "null")) ?? preset(); } catch { return preset(); }
}

/** Stored pins carry only immutable source identity, never fetched data or log buffers. */
export function parsePin(value: unknown): WorkbenchSelection | null {
  if (!value || typeof value !== "object") return null;
  const pin = value as WorkbenchSelection;
  const resource = pin.resource, project = resource?.project;
  const bounded = (v: unknown, max: number) => typeof v === "string" && v.length > 0 && v.length <= max;
  if (!project || !bounded(project.namespace, 63) || !bounded(project.name, 253) || !bounded(project.uid, 128) || !bounded(resource.name, 253) || !bounded(resource.uid, 128)) return null;
  if (resource.kind === "Project" && (resource.uid !== project.uid || resource.name !== project.name)) return null;
  const dispatch = pin.dispatch;
  if (dispatch) {
    if (!dispatch.owner?.project || resourceID(dispatch.owner) !== resourceID(resource) || dispatch.owner.name !== resource.name || dispatch.owner.project.name !== project.name || !bounded(dispatch.jobName, 253) || !bounded(dispatch.jobUid, 128)) return null;
    if (Boolean(dispatch.podName) !== Boolean(dispatch.podUid) || dispatch.podName !== undefined && !bounded(dispatch.podName, 253) || dispatch.podUid !== undefined && !bounded(dispatch.podUid, 128) || dispatch.container !== undefined && !bounded(dispatch.container, 63)) return null;
    if (dispatch.attempt !== undefined && (!Number.isInteger(dispatch.attempt) || dispatch.attempt < 1) || dispatch.verificationIteration !== undefined && (!Number.isInteger(dispatch.verificationIteration) || dispatch.verificationIteration < 0)) return null;
  }
  try {
    const parsed = selectionFromURL(selectionURL(pin, "https://layout.invalid/workbench"));
    if (!parsed) return null;
    if (parsed.dispatch && dispatch) parsed.dispatch = { ...parsed.dispatch, ...(dispatch.attempt !== undefined ? { attempt: dispatch.attempt } : {}), ...(dispatch.verificationIteration !== undefined ? { verificationIteration: dispatch.verificationIteration } : {}) };
    return parsed;
  } catch { return null; }
}
