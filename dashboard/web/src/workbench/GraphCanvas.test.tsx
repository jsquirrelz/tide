import { fireEvent, render, screen } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, expect, it, vi } from "vitest";
import GraphCanvas from "./GraphCanvas";

const pane = vi.hoisted(() => ({ width: 612, height: 278, fitView: vi.fn() }));

vi.mock("@xyflow/react", () => ({
  useStore: (select: (state: typeof pane) => number) => select(pane),
  useReactFlow: () => pane,
  ReactFlow: ({ children, viewport, onMoveStart }: {
    children: ReactNode; viewport?: unknown; onMoveStart: (event: unknown) => void;
  }) => {
    // A controlled viewport reapplies the old transform after a resize.
    expect(viewport).toBeUndefined();
    return <div onPointerDown={onMoveStart}>{children}</div>;
  },
  Controls: ({ onZoomIn, onZoomOut, onFitView }: Record<string, () => void>) => <>
    <button onClick={onZoomIn}>In</button>
    <button onClick={onZoomOut}>Out</button>
    <button onClick={onFitView}>Fit</button>
  </>,
}));

afterEach(() => {
  vi.useRealTimers();
  pane.fitView.mockClear();
  pane.width = 612;
  pane.height = 278;
});

it.each(["pan", "In", "Out"])("fits pane changes until %s, then waits for Fit", action => {
  vi.useFakeTimers();
  const graph = () => <GraphCanvas label="Workflow" nodes={[]} edges={[]} onSelect={vi.fn()} />;
  const { rerender } = render(graph());
  function refresh() {
    rerender(graph());
    vi.runOnlyPendingTimers();
  }
  refresh();
  expect(pane.fitView).not.toHaveBeenCalled();
  pane.width = 540;
  refresh();
  expect(pane.fitView).toHaveBeenCalledTimes(1);

  if (action === "pan") fireEvent.pointerDown(screen.getByText("Fit"));
  else fireEvent.click(screen.getByText(action));
  pane.height = 400;
  refresh();
  expect(pane.fitView).toHaveBeenCalledTimes(1);
  fireEvent.click(screen.getByText("Fit"));
  pane.height = 300;
  refresh();
  expect(pane.fitView).toHaveBeenCalledTimes(2);
});
