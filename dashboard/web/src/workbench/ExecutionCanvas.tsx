import { useMemo, useState } from "react";
import { Controls, MarkerType, Position, ReactFlow, type Edge, type Node, type Viewport } from "@xyflow/react";
import "@xyflow/react/dist/style.css";
import type { ExecutionGraph } from "./ExecutionWorkflow";
import type { ProjectScope, WorkbenchSelection } from "./identity";

export default function ExecutionCanvas({ graph, project, onSelect, selectedUid }: {
  selectedUid?: string; graph: ExecutionGraph; project: ProjectScope; onSelect: (selection: WorkbenchSelection) => void;
}) {
  const [viewport, setViewport] = useState<Viewport>({ x: 12, y: 12, zoom: 0.7 });
  const { nodes, edges } = useMemo(() => {
    const positions = new Map<string, { x: number; y: number; wave: number }>();
    graph.waves.forEach((wave, column) => wave.forEach((uid, row) => positions.set(uid, { x: column * 280, y: row * 108, wave: column })));
    const nodes: Node[] = graph.tasks.map((task, index) => {
      const position = positions.get(task.uid);
      const description = `${task.state || "Unknown"} · attempt ${task.attempt}${task.winner ? " · winner" : ""}${task.reduceStrategy ? ` · reducer: ${task.reduceStrategy}` : ""}`;
      return { id: task.uid, selected: task.uid === selectedUid, position: position ?? { x: 0, y: index * 108 },
        data: { label: <><small>{position ? `Wave ${position.wave}` : "Unscheduled"}</small><strong>{task.name}</strong><small>{description}</small></> },
        ariaLabel: `${task.name}: ${description}`, sourcePosition: Position.Right, targetPosition: Position.Left,
        style: { width: 200, minHeight: 76 }, draggable: false, connectable: false };
    });
    const edges: Edge[] = graph.edges.map(edge => ({ id: `${edge.fromUid}/${edge.toUid}`, source: edge.fromUid, target: edge.toUid,
      type: "smoothstep", markerEnd: { type: MarkerType.ArrowClosed }, ariaLabel: `${edge.toUid} requires ${edge.fromUid}` }));
    return { nodes, edges };
  }, [graph, selectedUid]);
  return <div className="tide-execution-canvas" aria-label="Execution graph canvas">
    <ReactFlow nodes={nodes} edges={edges} viewport={viewport} onViewportChange={setViewport}
      fitView minZoom={0.1} maxZoom={2} nodesDraggable={false} nodesConnectable={false}
      edgesReconnectable={false} deleteKeyCode={null} onlyRenderVisibleElements
      onNodeClick={(_, node) => { const task = graph.tasks.find(t => t.uid === node.id); if (task) onSelect({ resource: { project, kind: task.kind, name: task.name, uid: task.uid } }); }}
      colorMode="dark" proOptions={{ hideAttribution: true }}>
      <Controls showInteractive={false} />
    </ReactFlow>
  </div>;
}
