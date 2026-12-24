import { useEffect, useRef, type MutableRefObject } from "react";
import { Controls, ReactFlow, useReactFlow, useStore, type Edge, type Node } from "@xyflow/react";
import "@xyflow/react/dist/style.css";

function GraphControls({ autoFit }: { autoFit: MutableRefObject<boolean> }) {
  const width = useStore(state => state.width);
  const height = useStore(state => state.height);
  const { fitView } = useReactFlow();

  // React Flow handles the initial fit. Follow the measured pane size until
  // the operator takes over, then leave the viewport alone until Fit is used.
  const previous = useRef({ width, height });
  useEffect(() => {
    const old = previous.current;
    previous.current = { width, height };
    if (!width || !height || (width === old.width && height === old.height)) return;
    const frame = requestAnimationFrame(() => {
      if (autoFit.current) void fitView();
    });
    return () => cancelAnimationFrame(frame);
  }, [width, height, fitView, autoFit]);

  const manual = () => { autoFit.current = false; };
  return <Controls showInteractive={false} onZoomIn={manual} onZoomOut={manual}
    onFitView={() => { autoFit.current = true; }} />;
}

export default function GraphCanvas({ label, nodes, edges, onSelect }: {
  label: string; nodes: Node[]; edges: Edge[]; onSelect: (uid: string) => void;
}) {
  const autoFit = useRef(true);
  return <div className="tide-execution-canvas" aria-label={label}>
    <ReactFlow nodes={nodes} edges={edges}
      fitView minZoom={0.1} maxZoom={2} nodesDraggable={false} nodesConnectable={false}
      edgesReconnectable={false} deleteKeyCode={null} onlyRenderVisibleElements
      onMoveStart={event => { if (event) autoFit.current = false; }}
      onNodeClick={(_, node) => onSelect(node.id)}
      colorMode="dark" proOptions={{ hideAttribution: true }}>
      <GraphControls autoFit={autoFit} />
    </ReactFlow>
  </div>;
}
