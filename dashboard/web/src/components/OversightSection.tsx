import ClipboardCopyAction from "./ClipboardCopyAction";
import type { ProjectBlockingCondition } from "./ConditionBadge";

/**
 * `<OversightSection>` (62-UI-SPEC §Component Contract 3, OVR-01/02/03).
 *
 * Mounts in `NodeDetailPanel` content for `milestone`/`phase`/`plan` kinds,
 * last in the scroll content. Every button is a `<ClipboardCopyAction>` —
 * no fetch, no mutation, no confirmation modal anywhere. Running the pasted
 * command in the operator's terminal IS the confirmation (D-D6 doctrine).
 *
 * D-62-12a corrections applied here (verified against the shipped CLI so a
 * pasted command never errors, per 62-UI-SPEC's own instruction):
 *   - Cull copies `--force` (62-06 shipped it as a required flag).
 *   - Every `tide rescope` invocation copies `--goal-file <edited.md>`
 *     (62-09 shipped it as a required flag) — this applies to BOTH the
 *     primary Rescope button AND the Culled-node "Rescope parent"
 *     replacement, since both invoke the same CLI verb with the same
 *     requirement (D-62-12a names the primary button explicitly; the
 *     Culled-node row is the same correction applied for the same reason).
 */

export type OversightSectionKind = "milestone" | "phase" | "plan";

const PARENT_KIND: Record<OversightSectionKind, string> = {
  milestone: "project",
  phase: "milestone",
  plan: "phase",
};

export type OversightSectionProps = {
  kind: OversightSectionKind;
  name: string;
  /** Raw wire status string (childRef.phase) — compared byte-for-byte
   *  against "Culled" per the wire-mirror rule, no StatusValue coercion
   *  needed for this single comparison. */
  status: string;
  /** The node's own parent name (childRef.parent) — used only for the
   *  Culled-node "Rescope parent" replacement. Parent KIND is derived
   *  internally from `kind` (milestone→project, phase→milestone,
   *  plan→phase) so the mount point never re-decides. */
  parentName: string;
  /** Node-scoped blocking conditions (RescopeHold, BudgetExhausted). */
  blockingConditions: ProjectBlockingCondition[];
};

export default function OversightSection({
  kind,
  name,
  status,
  parentName,
  blockingConditions,
}: OversightSectionProps) {
  const isCulled = status === "Culled";
  const isBreached = blockingConditions.some((c) => c.type === "BudgetExhausted");

  return (
    <div
      data-testid="oversight-section"
      className="border-t border-[var(--color-border-subtle)] px-6 py-4"
    >
      <div
        className="text-[var(--color-text-muted)]"
        style={{
          fontSize: "11px",
          textTransform: "uppercase",
          letterSpacing: "0.04em",
        }}
      >
        Oversight
      </div>
      <div className="mt-2 flex flex-col gap-2">
        {isCulled ? (
          // D-06 recovery path — the ONLY verb on a terminal node.
          <ClipboardCopyAction
            variant="secondary"
            label="Rescope parent"
            command={`tide rescope ${PARENT_KIND[kind]}/${parentName} --goal-file <edited.md>`}
            description="A culled node cannot be revived — rescope the parent to re-plan fresh work."
          />
        ) : (
          <>
            {isBreached && (
              <ClipboardCopyAction
                variant="primary"
                label="Resume"
                command={`tide resume ${kind}/${name}`}
                description="Lifts the budget park after the envelope is raised."
              />
            )}
            <ClipboardCopyAction
              variant="secondary"
              label="Rescope"
              command={`tide rescope ${kind}/${name} --goal-file <edited.md>`}
              description="Edits this node's goal text and re-plans the subtree. The re-plan parks for your approval."
            />
            {(kind === "milestone" || kind === "phase") && (
              <ClipboardCopyAction
                variant="secondary"
                label="Set budget"
                command={`tide budget set ${kind}/${name} --amount <cents>`}
                description="Sets this node's budget envelope. Replace <cents> with the amount."
              />
            )}
            <ClipboardCopyAction
              variant="destructive"
              label="Cull"
              command={`tide cull ${kind}/${name} --force`}
              description="Irreversible — marks this subtree superseded, kills in-flight pods, refunds unspent budget."
            />
          </>
        )}
      </div>
    </div>
  );
}
