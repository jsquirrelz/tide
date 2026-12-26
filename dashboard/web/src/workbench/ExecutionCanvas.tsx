import { useMemo } from "react";
import { MarkerType, Position, type Edge, type Node } from "@xyflow/react";
import GraphCanvas from "./GraphCanvas";
import type { ExecutionGraph } from "./ExecutionWorkflow";
import type { ProjectScope, WorkbenchSelection } from "./identity";
import RunStateLabel, { runLabel } from "./RunState";

export default function ExecutionCanvas({ graph, project, onSelect, selectedUid }: {
  selectedUid?: string; graph: ExecutionGraph; project: ProjectScope; onSelect: (selection: WorkbenchSelection) => void;
}) {
  const { nodes, edges } = useMemo(() => {
    const positions = new Map<string, { x: number; y: number; wave: number }>();
    graph.waves.forEach((wave, column) => wave.forEach((uid, row) => positions.set(uid, { x: column * 280, y: row * 108, wave: column })));
    const nodes: Node[] = graph.tasks.map((task, index) => {
      const position = positions.get(task.uid);
      const title = task.title || task.name;
      return { id: task.uid, selected: task.uid === selectedUid, className: task.runState && `tide-node--${task.runState}`, position: position ?? { x: 0, y: index * 108 },
        data: { label: <><small>{position ? `Wave ${position.wave}` : "Unscheduled"}</small><strong>{title}</strong><small><RunStateLabel run={task.runState} state={task.state} /> · attempt {task.attempt}</small></> },
        ariaLabel: `${title}: ${runLabel(task.runState, task.state)} · attempt ${task.attempt}`, sourcePosition: Position.Right, targetPosition: Position.Left,
        style: { width: 200, minHeight: 76 }, draggable: false, connectable: false };
    });
    const edges: Edge[] = graph.edges.map(edge => ({ id: `${edge.fromUid}/${edge.toUid}`, source: edge.fromUid, target: edge.toUid,
      type: "smoothstep", markerEnd: { type: MarkerType.ArrowClosed }, ariaLabel: `${edge.toUid} requires ${edge.fromUid}` }));
    return { nodes, edges };
  }, [graph, selectedUid]);
  return <GraphCanvas label="Execution graph canvas" nodes={nodes} edges={edges}
    onSelect={uid => {
      const task = graph.tasks.find(t => t.uid === uid);
      if (task) onSelect({ resource: { project, kind: task.kind, name: task.name, uid: task.uid } });
    }} />;
}
