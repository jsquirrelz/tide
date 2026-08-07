import ConditionBadge, { type ProjectBlockingCondition } from "./ConditionBadge";
import ClipboardCopyAction from "./ClipboardCopyAction";
import type { EnvelopeSummary } from "../lib/api";

/**
 * `<BudgetEnvelopeSection>` (62-UI-SPEC §Component Contract 2, OVR-03).
 *
 * Mounts in `NodeDetailPanel` content for `milestone`/`phase` kinds only,
 * after ArtifactViewer and before `<OversightSection>`. Renders the
 * token-only two-segment envelope meter (settled solid, reserved 50%-alpha)
 * plus a breach row when the node carries `BudgetExhausted`.
 *
 * Eligibility is owned HERE, not by the mount point (62-UI-SPEC's explicit
 * rule): a `plan` kind or an unset envelope both render nothing — absence
 * renders nothing, zero noise.
 *
 * SCOPE (WR-03): `settledCents` / `reservedCents` meter LEAF EXECUTOR spend
 * only. The verify/panel/reduce tier rolls its usage straight into the
 * project-wide budget without ever touching a Task leaf, and level planner
 * spend has no leaf to attribute to — so this gauge always shows a SUBSET of
 * the project total shown elsewhere in the dashboard, by design. The
 * aria-label wording is locked by 62-UI-SPEC §Component Contract 2 and is
 * deliberately left unchanged; see `v1alpha3.BudgetEnvelope`'s SCOPE note
 * for the full derivation.
 */

export type BudgetEnvelopeSectionKind = "milestone" | "phase" | "plan";

export type BudgetEnvelopeSectionProps = {
  kind: BudgetEnvelopeSectionKind;
  name: string;
  /** Absent (never a zeroed {0,0,0}) when the node has no envelope set. */
  envelope: EnvelopeSummary | undefined;
  /** Node-scoped blocking conditions (RescopeHold, BudgetExhausted). */
  blockingConditions: ProjectBlockingCondition[];
};

/** cents → `$X.XX` (two decimals). Mirrors ProjectSettingsPanel.tsx's convention. */
function dollars(cents: number): string {
  return "$" + (cents / 100).toFixed(2);
}

/** ratio (0..1) → a CSS percentage string, rounded to 2 decimals to avoid
 *  floating-point drift (e.g. `1 - 0.9` !== `0.1` in IEEE 754) surfacing as
 *  ugly `9.999999999999998%` widths. */
function pct(ratio: number): string {
  return `${Math.round(ratio * 10000) / 100}%`;
}

export default function BudgetEnvelopeSection({
  kind,
  name,
  envelope,
  blockingConditions,
}: BudgetEnvelopeSectionProps) {
  // Eligibility owned here (62-UI-SPEC §Component Contract 2): Plan gets no
  // gauge (envelopes are Milestone/Phase-only per OVR-03), and an unset
  // envelope renders no section at all.
  if (kind === "plan" || !envelope) return null;

  const { allocatedCents, settledCents, reservedCents } = envelope;
  const breachCondition = blockingConditions.find(
    (c) => c.type === "BudgetExhausted",
  );
  const isBreached = breachCondition !== undefined;

  // Ratio math guards allocatedCents === 0 (a degenerate but reachable
  // config) — never divide by zero.
  const settledRatio =
    allocatedCents > 0 ? Math.min(settledCents / allocatedCents, 1) : 0;
  const reservedRatio =
    allocatedCents > 0
      ? Math.min(reservedCents / allocatedCents, 1 - settledRatio)
      : 0;
  const commitmentRatio =
    allocatedCents > 0 ? (settledCents + reservedCents) / allocatedCents : 0;

  // Fill token by commitment ratio (62-UI-SPEC table) — the exact comparison
  // the dispatch gate makes. Breach is halt-class purple, never error red.
  let fillToken: string;
  if (commitmentRatio >= 1 || isBreached) {
    fillToken = "var(--color-status-blocked)";
  } else if (commitmentRatio >= 0.8) {
    fillToken = "var(--color-status-warning)";
  } else {
    fillToken = "var(--color-status-success)";
  }

  const committedCents = settledCents + reservedCents;

  return (
    <div
      data-testid="budget-envelope-section"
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
        Budget envelope
      </div>
      <div
        data-testid="budget-envelope-figures"
        className="mt-1 text-[var(--color-text-primary)]"
        style={{ fontFamily: "var(--font-mono)", fontSize: "13px" }}
      >
        {`spent ${dollars(settledCents)} · reserved ${dollars(reservedCents)} · of ${dollars(allocatedCents)} envelope`}
      </div>
      <div
        role="meter"
        aria-valuemin={0}
        aria-valuemax={allocatedCents}
        aria-valuenow={committedCents}
        aria-label={`Budget envelope: ${dollars(committedCents)} of ${dollars(allocatedCents)} committed`}
        data-testid="budget-envelope-meter"
        className="mt-2 h-2 w-full overflow-hidden rounded"
        style={{
          background: "var(--color-surface-overlay)",
          position: "relative",
        }}
      >
        <span
          data-testid="budget-envelope-settled-segment"
          className="absolute inset-y-0 left-0"
          style={{
            width: pct(settledRatio),
            background: fillToken,
          }}
        />
        <span
          data-testid="budget-envelope-reserved-segment"
          className="absolute inset-y-0"
          style={{
            left: pct(settledRatio),
            width: pct(reservedRatio),
            background: `color-mix(in srgb, ${fillToken} 50%, transparent)`,
          }}
        />
      </div>
      {isBreached && breachCondition && (
        <div
          data-testid="budget-envelope-breach-row"
          className="mt-3 flex flex-col gap-2"
        >
          <div>
            <ConditionBadge condition={breachCondition} />
          </div>
          <ClipboardCopyAction
            variant="primary"
            label="Resume"
            command={`tide resume ${kind}/${name}`}
            description="Lifts the budget park after the envelope is raised."
          />
        </div>
      )}
    </div>
  );
}
