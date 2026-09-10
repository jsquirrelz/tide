import { Award, SquareTerminal } from "lucide-react";
import type { Node, NodeProps } from "@xyflow/react";

import TideNodeShell from "./TideNodeShell";
import type { StatusValue } from "./StatusBadge";

/**
 * <TaskNode> — leaf node in the Execution DAG (UI-SPEC §5).
 *
 *   Width: 260px · Min height: 64px · Kind icon: SquareTerminal
 *   Header label: "<name>"
 *   Summary line: "wave <N> · attempt <K>"
 *
 * Click opens the TaskDetailDrawer (UI-SPEC §5 + §7).
 *
 * Phase 56 D-16: tidepoolBadge/tidepoolWinner are additive, optional fields —
 * only the GlobalExecutionDAGView's tidepool reduce/sibling cards ever set
 * them, so plain-graph nodes (undefined on both) render byte-identical to
 * today (no badge, no marker).
 */
export type TaskNodeData = {
  name: string;
  status: StatusValue;
  waveIndex: number;
  attempt: number;
  /** Reduce-node badge text, e.g. "quorum 2/3" (strategy + minSuccess/N tally). */
  tidepoolBadge?: string;
  /** True on the one sibling a tidepool reduce step selected as winner. */
  tidepoolWinner?: boolean;
} & Record<string, unknown>;

type TaskNodeType = Node<TaskNodeData, "task">;

export default function TaskNode({ data, selected }: NodeProps<TaskNodeType>) {
  const extraBadges =
    data.tidepoolBadge || data.tidepoolWinner ? (
      <>
        {data.tidepoolWinner && (
          <span
            data-testid="tidepool-winner-marker"
            title="Tidepool winner"
            className="inline-flex items-center"
            style={{ color: "var(--color-accent)" }}
          >
            <Award size={12} aria-hidden="true" />
          </span>
        )}
        {data.tidepoolBadge && (
          <span
            data-testid="tidepool-reduce-badge"
            className="inline-flex items-center rounded px-1.5 py-0.5"
            style={{
              fontFamily: "var(--font-mono)",
              fontSize: "11px",
              fontWeight: 600,
              color: "var(--color-accent)",
              background: "color-mix(in srgb, var(--color-accent) 15%, transparent)",
              border: "1px solid color-mix(in srgb, var(--color-accent) 40%, transparent)",
            }}
          >
            {data.tidepoolBadge}
          </span>
        )}
      </>
    ) : undefined;

  return (
    <TideNodeShell
      kind="task"
      name={data.name}
      headerLabel={data.name}
      status={data.status}
      icon={SquareTerminal}
      iconName="SquareTerminal"
      summary={`wave ${data.waveIndex} · attempt ${data.attempt}`}
      selected={selected}
      width={260}
      minHeight={64}
      handleAxis="horizontal"
      extraBadges={extraBadges}
    />
  );
}
