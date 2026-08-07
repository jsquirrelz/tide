import { Flag } from "lucide-react";
import type { Node, NodeProps } from "@xyflow/react";

import TideNodeShell from "./TideNodeShell";
import type { StatusValue } from "./StatusBadge";
import type { ProjectBlockingCondition } from "./ConditionBadge";
import { pluralize } from "../lib/pluralize";

/**
 * <MilestoneNode> — second level in the Planning DAG (UI-SPEC §5).
 *
 *   Width: 340px · Min height: 84px · Kind icon: Flag
 *   Header label: "<name>"
 *   Summary line: "<p> phases · <q> plans"
 */
export type MilestoneNodeData = {
  name: string;
  status: StatusValue;
  phasesCount: number;
  plansCount: number;
  /** 62-UI-SPEC §Component Contract 1: node-scoped blocking conditions
   *  (RescopeHold, BudgetExhausted). buildPlanningGraph always supplies this
   *  (via `?? []`), mirroring ProjectNodeData's contract. */
  blockingConditions: ProjectBlockingCondition[];
} & Record<string, unknown>;

type MilestoneNodeType = Node<MilestoneNodeData, "milestone">;

export default function MilestoneNode({ data, selected }: NodeProps<MilestoneNodeType>) {
  return (
    <TideNodeShell
      kind="milestone"
      name={data.name}
      headerLabel={data.name}
      status={data.status}
      icon={Flag}
      iconName="Flag"
      summary={`${pluralize(data.phasesCount, "phase")} · ${pluralize(data.plansCount, "plan")}`}
      selected={selected}
      width={340}
      minHeight={84}
      handleAxis="horizontal"
      /* 37-08: Milestone nodes are clickable — a ("milestone", name) click
       * routes to the ArtifactViewer (D-05) via the kind-aware context. */
      /* 62-UI-SPEC §Component Contract 1: pass blocking conditions through
       * to TideNodeShell (the RescopeHold/BudgetExhausted glance treatment). */
      blockingConditions={data.blockingConditions}
    />
  );
}
