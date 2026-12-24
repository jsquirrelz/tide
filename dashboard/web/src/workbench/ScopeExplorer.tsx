import { useEffect, useMemo, useRef, useState } from "react";
import { resourceID, type WorkbenchSelection } from "./identity";
import type { WorkbenchScope } from "./readModel";

type Row = { scope: WorkbenchScope; id: string; depth: number; children: string[]; descendants: number };
export function scopeTree(scopes: WorkbenchScope[]): Row[] {
  const children = new Map<string | undefined, WorkbenchScope[]>();
  for (const scope of scopes) children.set(scope.parentID, [...(children.get(scope.parentID) ?? []), scope]);
  const rows: Row[] = [], seen = new Set<string>();
  function visit(scope: WorkbenchScope, depth: number) {
    const id = resourceID(scope.key); if (seen.has(id)) return; seen.add(id);
    const direct = children.get(id) ?? [];
    const row: Row = { scope, id, depth, children: direct.map(s => resourceID(s.key)), descendants: 0 };
    rows.push(row); const start = rows.length;
    for (const child of direct) visit(child, depth + 1);
    row.descendants = rows.length - start;
  }
  for (const root of children.get(undefined) ?? []) visit(root, 1);
  return rows;
}

export default function ScopeExplorer({ scopes, selection, search, onSelect }: { scopes: WorkbenchScope[]; selection: WorkbenchSelection; search: string; onSelect: (value: WorkbenchSelection) => void }) {
  const rows = useMemo(() => scopeTree(scopes), [scopes]);
  const byID = useMemo(() => new Map(rows.map(row => [row.id, row])), [rows]);
  const selectedID = resourceID(selection.resource);
  const ancestors: string[] = [];
  let selectedParent = byID.get(selectedID)?.scope.parentID;
  while (selectedParent) { ancestors.push(selectedParent); selectedParent = byID.get(selectedParent)?.scope.parentID; }
  // Polls recreate scope objects. Reveal only when selection or its ancestry
  // changes, so ordinary refreshes respect an explicit keyboard collapse.
  const revealPath = JSON.stringify(ancestors);
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());
  const [focused, setFocused] = useState(selectedID);
  const [activeOnly, setActiveOnly] = useState(false);
  const elements = useRef(new Map<string, HTMLButtonElement>());
  useEffect(() => {
    setCollapsed(previous => {
      const next = new Set(previous);
      for (const parent of JSON.parse(revealPath) as string[]) next.delete(parent);
      return next;
    });
  }, [selectedID, revealPath]);
  const matches = new Set(rows.filter(row => `${row.scope.title} ${row.scope.nativeKind} ${row.scope.state}`.toLowerCase().includes(search.toLowerCase())).map(row => row.id));
  if (search) for (const id of [...matches]) { let parent = byID.get(id)?.scope.parentID; while (parent) { matches.add(parent); parent = byID.get(parent)?.scope.parentID; } }
  const visible = rows.filter(row => {
    if (activeOnly) return !["Project", "Task"].includes(row.scope.nativeKind) && !["Accepted", "Succeeded", "Complete", "Failed", "Culled", "Superseded"].includes(row.scope.state) && matches.has(row.id);
    if (!matches.has(row.id)) return false;
    if (!search) { let parent = row.scope.parentID; while (parent) { if (collapsed.has(parent)) return false; parent = byID.get(parent)?.scope.parentID; } }
    return true;
  });
  const focusID = visible.some(row => row.id === focused) ? focused : visible[0]?.id;
  function focus(id?: string) { if (id) { setFocused(id); elements.current.get(id)?.focus(); } }
  function toggle(id: string) { setCollapsed(previous => { const next = new Set(previous); if (next.has(id)) next.delete(id); else next.add(id); return next; }); }
  return <>
    <label><input type="checkbox" checked={activeOnly} onChange={event => setActiveOnly(event.target.checked)} />Active scopes · flat view</label>
    <div role="tree" aria-label="Stage scopes" className="tide-explorer">
      {visible.map((row, index) => <button key={row.id} ref={element => { if (element) elements.current.set(row.id, element); else elements.current.delete(row.id); }} role="treeitem" aria-level={activeOnly ? 1 : row.depth} aria-selected={selectedID === row.id} aria-expanded={!activeOnly && row.children.length ? search ? true : !collapsed.has(row.id) : undefined} tabIndex={focusID === row.id ? 0 : -1} style={{ paddingInlineStart: `${8 + (activeOnly ? 0 : Math.min(row.depth - 1, 6)) * 12}px` }} onFocus={() => setFocused(row.id)} onClick={() => onSelect({ resource: row.scope.key })} onKeyDown={event => {
        if (!["ArrowDown", "ArrowUp", "ArrowRight", "ArrowLeft", "Home", "End"].includes(event.key)) return;
        event.preventDefault();
        if (event.key === "ArrowDown") focus(visible[index + 1]?.id);
        if (event.key === "ArrowUp") focus(visible[index - 1]?.id);
        if (event.key === "Home") focus(visible[0]?.id);
        if (event.key === "End") focus(visible.at(-1)?.id);
        if (!activeOnly && !search && event.key === "ArrowRight" && row.children.length) { if (collapsed.has(row.id)) toggle(row.id); else focus(row.children[0]); }
        if (!activeOnly && !search && event.key === "ArrowLeft") { if (row.children.length && !collapsed.has(row.id)) toggle(row.id); else focus(row.scope.parentID); }
      }}><span>{row.children.length > 0 && !activeOnly && <span aria-hidden="true" onClick={event => { if (!search) { event.stopPropagation(); toggle(row.id); } }}>{collapsed.has(row.id) && !search ? "▸ " : "▾ "}</span>}{row.scope.title}</span><small>{row.scope.nativeKind} · {row.scope.state || "Unknown"}{row.descendants ? ` · ${row.descendants} descendants` : ""}</small></button>)}
    </div>
    {!visible.length && <p>No scopes match this view.</p>}
  </>;
}
