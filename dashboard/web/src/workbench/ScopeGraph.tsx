import { useMemo, useState } from "react";
import { Controls, MarkerType, Position, ReactFlow, type Edge, type Node, type Viewport } from "@xyflow/react";
import "@xyflow/react/dist/style.css";
import type { WorkbenchScope } from "./legacy";
import type { WorkbenchSelection } from "./identity";

export type ScopeEdge = { from: string; to: string };

/** Layout ranks are presentation only. Cycles stay visible without inventing an order. */
export function scopeGraphLayout(scopes: WorkbenchScope[], links: ScopeEdge[]) {
  const byUID = new Map(scopes.map(scope => [scope.key.uid, scope]));
  const edges = [...new Map(links.filter(e => byUID.has(e.from) && byUID.has(e.to)).map(e => [`${e.from}/${e.to}`, e])).values()];
  const incoming = new Map(scopes.map(s => [s.key.uid, 0]));
  const next = new Map<string, string[]>(), rank = new Map<string, number>();
  for (const edge of edges) { incoming.set(edge.to, incoming.get(edge.to)! + 1); next.set(edge.from, [...(next.get(edge.from) ?? []), edge.to]); }
  const queue = scopes.filter(s => incoming.get(s.key.uid) === 0).map(s => s.key.uid);
  for (const uid of queue) rank.set(uid, 0);
  for (let i = 0; i < queue.length; i++) {
    const uid = queue[i];
    for (const child of next.get(uid) ?? []) {
      rank.set(child, Math.max(rank.get(child) ?? 0, rank.get(uid)! + 1));
      incoming.set(child, incoming.get(child)! - 1);
      if (incoming.get(child) === 0) queue.push(child);
    }
  }
  const unresolved = scopes.filter(s => incoming.get(s.key.uid)! > 0).map(s => s.key.uid);
  const last = Math.max(0, ...rank.values()) + 1, rows = new Map<number, number>();
  const positions = new Map(scopes.map(scope => {
    const column = incoming.get(scope.key.uid)! > 0 ? last : rank.get(scope.key.uid) ?? 0;
    const row = rows.get(column) ?? 0; rows.set(column, row + 1);
    return [scope.key.uid, { x: column * 270, y: row * 105 }];
  }));
  return { positions, edges, unresolved };
}

export default function ScopeGraph({ scopes, links, relationship, selectedUid, onSelect }: {
  scopes: WorkbenchScope[]; links: ScopeEdge[]; relationship: "Containment" | "Planning";
  selectedUid?: string; onSelect: (selection: WorkbenchSelection) => void;
}) {
  const [viewport, setViewport] = useState<Viewport>({ x: 12, y: 12, zoom: 0.7 });
  const graph = useMemo(() => {
    // Large inventories retain their complete accessible lists below the bounded canvas.
    const shown = scopes.slice(0, 256), ids = new Set(shown.map(s => s.key.uid));
    const eligible = links.filter(e => ids.has(e.from) && ids.has(e.to));
    const layout = scopeGraphLayout(shown, eligible.slice(0, 1024));
    const nodes: Node[] = shown.map(scope => ({ id: scope.key.uid, position: layout.positions.get(scope.key.uid)!,
      selected: scope.key.uid === selectedUid, data: { label: <><strong>{scope.title}</strong><small>{scope.nativeKind} · {scope.state || "Unknown"}</small></> },
      ariaLabel: `${scope.title}: ${scope.nativeKind}, ${scope.state || "Unknown"}`,
      sourcePosition: Position.Right, targetPosition: Position.Left, style: { width: 200, minHeight: 65 }, draggable: false, connectable: false }));
    const edges: Edge[] = layout.edges.map(e => ({ id: `${e.from}/${e.to}`, source: e.from, target: e.to, type: "smoothstep",
      markerEnd: { type: MarkerType.ArrowClosed }, ariaLabel: `${relationship}: ${e.from} → ${e.to}` }));
    return { nodes, edges, unresolved: layout.unresolved, limited: shown.length < scopes.length || eligible.length > 1024 || eligible.length < links.length };
  }, [scopes, links, selectedUid, relationship]);
  if (!scopes.length) return null;
  return <>
    {graph.limited && <p role="status">Canvas limited to 256 scopes and 1,024 relationships. Use the complete lists below for remaining references.</p>}
    {!!graph.unresolved.length && <p role="status">A cycle prevents ordering part of this diagram. These scopes remain visible; positions do not authorize dispatch.</p>}
    <div className="tide-execution-canvas" aria-label={`${relationship} graph canvas`}>
      <ReactFlow nodes={graph.nodes} edges={graph.edges} viewport={viewport} onViewportChange={setViewport}
        fitView minZoom={0.1} maxZoom={2} nodesDraggable={false} nodesConnectable={false} edgesReconnectable={false}
        deleteKeyCode={null} onlyRenderVisibleElements colorMode="dark" proOptions={{ hideAttribution: true }}
        onNodeClick={(_, node) => { const scope = scopes.find(s => s.key.uid === node.id); if (scope) onSelect({ resource: scope.key }); }}>
        <Controls showInteractive={false} />
      </ReactFlow>
    </div>
  </>;
}
