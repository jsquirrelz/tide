import { describe, it, expect, afterEach } from "vitest";
import { render, screen, cleanup } from "@testing-library/react";

import BudgetEnvelopeSection from "./BudgetEnvelopeSection";
import type { ProjectBlockingCondition } from "./ConditionBadge";
import type { EnvelopeSummary } from "../lib/api";

afterEach(cleanup);

const BUDGET_EXHAUSTED: ProjectBlockingCondition = {
  type: "BudgetExhausted",
  reason: "EnvelopeExhausted",
  message: "Budget envelope exhausted for this node; dispatch parked while siblings flow",
  age: "3m 10s",
};

function makeEnvelope(overrides: Partial<EnvelopeSummary> = {}): EnvelopeSummary {
  return {
    allocatedCents: 10000,
    settledCents: 0,
    reservedCents: 0,
    ...overrides,
  };
}

describe("BudgetEnvelopeSection — eligibility (62-UI-SPEC §Component Contract 2)", () => {
  it("renders nothing for kind=plan even when an envelope is set", () => {
    const { container } = render(
      <BudgetEnvelopeSection
        kind="plan"
        name="04-13"
        envelope={makeEnvelope()}
        blockingConditions={[]}
      />,
    );
    expect(container).toBeEmptyDOMElement();
  });

  it("renders nothing when envelope is undefined (absence renders nothing)", () => {
    const { container } = render(
      <BudgetEnvelopeSection
        kind="milestone"
        name="ship-v1"
        envelope={undefined}
        blockingConditions={[]}
      />,
    );
    expect(container).toBeEmptyDOMElement();
  });

  it("renders for kind=milestone with a set envelope", () => {
    render(
      <BudgetEnvelopeSection
        kind="milestone"
        name="ship-v1"
        envelope={makeEnvelope()}
        blockingConditions={[]}
      />,
    );
    expect(screen.getByTestId("budget-envelope-section")).toBeInTheDocument();
  });

  it("renders for kind=phase with a set envelope", () => {
    render(
      <BudgetEnvelopeSection
        kind="phase"
        name="04-dashboard"
        envelope={makeEnvelope()}
        blockingConditions={[]}
      />,
    );
    expect(screen.getByTestId("budget-envelope-section")).toBeInTheDocument();
  });
});

describe("BudgetEnvelopeSection — figures line (62-UI-SPEC §Copywriting Contract)", () => {
  it("renders 'spent {$} · reserved {$} · of {$} envelope' in USD, never raw cents", () => {
    render(
      <BudgetEnvelopeSection
        kind="milestone"
        name="ship-v1"
        envelope={{ allocatedCents: 10000, settledCents: 3210, reservedCents: 500 }}
        blockingConditions={[]}
      />,
    );
    const figures = screen.getByTestId("budget-envelope-figures");
    expect(figures).toHaveTextContent("spent $32.10 · reserved $5.00 · of $100.00 envelope");
    // Never raw cents anywhere in the figures line.
    expect(figures.textContent).not.toMatch(/3210|10000|500\b/);
  });
});

describe("BudgetEnvelopeSection — meter anatomy + aria contract", () => {
  it("has role=meter with aria-valuemin/max/now and the locked aria-label", () => {
    render(
      <BudgetEnvelopeSection
        kind="milestone"
        name="ship-v1"
        envelope={{ allocatedCents: 10000, settledCents: 4000, reservedCents: 2000 }}
        blockingConditions={[]}
      />,
    );
    const meter = screen.getByRole("meter");
    expect(meter).toHaveAttribute("aria-valuemin", "0");
    expect(meter).toHaveAttribute("aria-valuemax", "10000");
    expect(meter).toHaveAttribute("aria-valuenow", "6000");
    expect(meter).toHaveAttribute(
      "aria-label",
      "Budget envelope: $60.00 of $100.00 committed",
    );
  });

  it("two left-aligned segments — settled solid, reserved adjacent at 50% alpha via color-mix", () => {
    render(
      <BudgetEnvelopeSection
        kind="milestone"
        name="ship-v1"
        envelope={{ allocatedCents: 10000, settledCents: 4000, reservedCents: 2000 }}
        blockingConditions={[]}
      />,
    );
    const settled = screen.getByTestId("budget-envelope-settled-segment");
    const reserved = screen.getByTestId("budget-envelope-reserved-segment");

    expect(settled.style.width).toBe("40%");
    expect(reserved.style.left).toBe("40%");
    expect(reserved.style.width).toBe("20%");
    // Reserved is the same fill token at 50% alpha via color-mix.
    expect(reserved.getAttribute("style") ?? "").toContain("color-mix");
    expect(reserved.getAttribute("style") ?? "").toContain("50%");
  });

  it("combined settled+reserved width is capped at 100% when they would overflow", () => {
    render(
      <BudgetEnvelopeSection
        kind="milestone"
        name="ship-v1"
        envelope={{ allocatedCents: 10000, settledCents: 9000, reservedCents: 5000 }}
        blockingConditions={[]}
      />,
    );
    const settled = screen.getByTestId("budget-envelope-settled-segment");
    const reserved = screen.getByTestId("budget-envelope-reserved-segment");
    expect(settled.style.width).toBe("90%");
    // Reserved would be 50% but is capped to the remaining 10%.
    expect(reserved.style.width).toBe("10%");
  });
});

describe("BudgetEnvelopeSection — fill-token thresholds (62-UI-SPEC table)", () => {
  it("commitment 0.79 → success token", () => {
    render(
      <BudgetEnvelopeSection
        kind="milestone"
        name="ship-v1"
        envelope={{ allocatedCents: 10000, settledCents: 7900, reservedCents: 0 }}
        blockingConditions={[]}
      />,
    );
    const settled = screen.getByTestId("budget-envelope-settled-segment");
    expect(settled.getAttribute("style") ?? "").toContain(
      "var(--color-status-success)",
    );
  });

  it("commitment 0.80 (exactly) → warning token", () => {
    render(
      <BudgetEnvelopeSection
        kind="milestone"
        name="ship-v1"
        envelope={{ allocatedCents: 10000, settledCents: 8000, reservedCents: 0 }}
        blockingConditions={[]}
      />,
    );
    const settled = screen.getByTestId("budget-envelope-settled-segment");
    expect(settled.getAttribute("style") ?? "").toContain(
      "var(--color-status-warning)",
    );
  });

  it("commitment 1.00 (exactly) → blocked token, never error red", () => {
    render(
      <BudgetEnvelopeSection
        kind="milestone"
        name="ship-v1"
        envelope={{ allocatedCents: 10000, settledCents: 10000, reservedCents: 0 }}
        blockingConditions={[]}
      />,
    );
    const settled = screen.getByTestId("budget-envelope-settled-segment");
    const style = settled.getAttribute("style") ?? "";
    expect(style).toContain("var(--color-status-blocked)");
    expect(style).not.toContain("var(--color-status-error)");
  });

  it("BudgetExhausted present at LOW commitment still forces the blocked token", () => {
    render(
      <BudgetEnvelopeSection
        kind="milestone"
        name="ship-v1"
        envelope={{ allocatedCents: 10000, settledCents: 500, reservedCents: 0 }}
        blockingConditions={[BUDGET_EXHAUSTED]}
      />,
    );
    const settled = screen.getByTestId("budget-envelope-settled-segment");
    const style = settled.getAttribute("style") ?? "";
    expect(style).toContain("var(--color-status-blocked)");
    expect(style).not.toContain("var(--color-status-success)");
    expect(style).not.toContain("var(--color-status-warning)");
  });
});

describe("BudgetEnvelopeSection — breach row", () => {
  it("renders the BudgetExhausted ConditionBadge + primary Resume button only when breached", () => {
    render(
      <BudgetEnvelopeSection
        kind="milestone"
        name="ship-v1"
        envelope={{ allocatedCents: 10000, settledCents: 500, reservedCents: 0 }}
        blockingConditions={[BUDGET_EXHAUSTED]}
      />,
    );
    expect(screen.getByTestId("budget-envelope-breach-row")).toBeInTheDocument();
    expect(screen.getByTestId("condition-badge-BudgetExhausted")).toBeInTheDocument();
    const resumeBtn = screen.getByRole("button", { name: "Resume" });
    expect(resumeBtn).toHaveAttribute("data-variant", "primary");
  });

  it("no breach row when BudgetExhausted is absent", () => {
    render(
      <BudgetEnvelopeSection
        kind="milestone"
        name="ship-v1"
        envelope={makeEnvelope()}
        blockingConditions={[]}
      />,
    );
    expect(screen.queryByTestId("budget-envelope-breach-row")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Resume" })).not.toBeInTheDocument();
  });
});
