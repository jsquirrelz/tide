import { afterEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";

import OversightSection from "./OversightSection";
import { ToastProvider } from "./ToastContainer";
import type { ProjectBlockingCondition } from "./ConditionBadge";

const BUDGET_EXHAUSTED: ProjectBlockingCondition = {
  type: "BudgetExhausted",
  reason: "EnvelopeExhausted",
  message: "Budget envelope exhausted for this node; dispatch parked while siblings flow",
  age: "3m 10s",
};

function renderSection(props: Partial<React.ComponentProps<typeof OversightSection>> = {}) {
  return render(
    <ToastProvider>
      <OversightSection
        kind={props.kind ?? "milestone"}
        name={props.name ?? "ship-v1"}
        status={props.status ?? "Running"}
        parentName={props.parentName ?? "my-project"}
        blockingConditions={props.blockingConditions ?? []}
      />
    </ToastProvider>,
  );
}

function ensureClipboardStub() {
  if (!("clipboard" in navigator)) {
    Object.defineProperty(navigator, "clipboard", {
      value: { writeText: async (_: string) => undefined },
      configurable: true,
      writable: true,
    });
  }
}

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe("OversightSection — read-only lock", () => {
  it("every button is a ClipboardCopyAction; no fetch, no form elements", () => {
    const { container } = renderSection();
    expect(container.querySelector("form, input, textarea, select")).toBeNull();
    container
      .querySelectorAll("button")
      .forEach((b) => expect(b.getAttribute("data-testid")).toMatch(/^clipboard-copy-/));
  });
});

describe("OversightSection — button set + order by kind/status (62-UI-SPEC §Component Contract 3)", () => {
  it("milestone, not breached, not culled: Rescope, Set budget, Cull (no Resume)", () => {
    renderSection({ kind: "milestone", name: "ship-v1" });
    const section = screen.getByTestId("oversight-section");
    const buttons = within(section).getAllByRole("button");
    expect(buttons.map((b) => b.textContent)).toEqual(["Rescope", "Set budget", "Cull"]);
    expect(buttons[buttons.length - 1]).toHaveAttribute("data-variant", "destructive");
  });

  it("phase, not breached: Rescope, Set budget, Cull", () => {
    renderSection({ kind: "phase", name: "04-dash" });
    const section = screen.getByTestId("oversight-section");
    const buttons = within(section).getAllByRole("button");
    expect(buttons.map((b) => b.textContent)).toEqual(["Rescope", "Set budget", "Cull"]);
  });

  it("plan, not breached: Rescope, Cull (no Set budget — plan/task have no envelope)", () => {
    renderSection({ kind: "plan", name: "04-13" });
    const section = screen.getByTestId("oversight-section");
    const buttons = within(section).getAllByRole("button");
    expect(buttons.map((b) => b.textContent)).toEqual(["Rescope", "Cull"]);
  });

  it("breached milestone: Resume leads (primary), then Rescope, Set budget, Cull last", () => {
    renderSection({
      kind: "milestone",
      name: "ship-v1",
      blockingConditions: [BUDGET_EXHAUSTED],
    });
    const section = screen.getByTestId("oversight-section");
    const buttons = within(section).getAllByRole("button");
    expect(buttons.map((b) => b.textContent)).toEqual([
      "Resume",
      "Rescope",
      "Set budget",
      "Cull",
    ]);
    expect(buttons[0]).toHaveAttribute("data-variant", "primary");
    expect(buttons[buttons.length - 1]).toHaveAttribute("data-variant", "destructive");
  });

  it("Culled node: exactly one 'Rescope parent' button replaces all four", () => {
    renderSection({
      kind: "phase",
      name: "04-dash",
      status: "Culled",
      parentName: "ship-v1",
      // Even with a stale breach condition present, Culled wins.
      blockingConditions: [BUDGET_EXHAUSTED],
    });
    const section = screen.getByTestId("oversight-section");
    const buttons = within(section).getAllByRole("button");
    expect(buttons).toHaveLength(1);
    expect(buttons[0]).toHaveTextContent("Rescope parent");
    expect(buttons[0]).toHaveAttribute("data-variant", "secondary");
  });
});

describe("OversightSection — copied commands match the shipped CLI (D-62-12a, T-62-12-02)", () => {
  it("Cull copies `tide cull {kind}/{name} --force`", async () => {
    ensureClipboardStub();
    const spy = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue(undefined);
    renderSection({ kind: "milestone", name: "ship-v1" });
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Cull" }));
    });
    expect(spy).toHaveBeenCalledWith("tide cull milestone/ship-v1 --force");
  });

  it("Rescope copies `tide rescope {kind}/{name} --goal-file <edited.md>`", async () => {
    ensureClipboardStub();
    const spy = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue(undefined);
    renderSection({ kind: "phase", name: "04-dash" });
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Rescope" }));
    });
    expect(spy).toHaveBeenCalledWith("tide rescope phase/04-dash --goal-file <edited.md>");
  });

  it("Set budget copies `tide budget set {kind}/{name} --amount <cents>`", async () => {
    ensureClipboardStub();
    const spy = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue(undefined);
    renderSection({ kind: "milestone", name: "ship-v1" });
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Set budget" }));
    });
    expect(spy).toHaveBeenCalledWith("tide budget set milestone/ship-v1 --amount <cents>");
  });

  it("Resume copies `tide resume {kind}/{name}`", async () => {
    ensureClipboardStub();
    const spy = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue(undefined);
    renderSection({
      kind: "milestone",
      name: "ship-v1",
      blockingConditions: [BUDGET_EXHAUSTED],
    });
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Resume" }));
    });
    expect(spy).toHaveBeenCalledWith("tide resume milestone/ship-v1");
  });

  it("Culled 'Rescope parent' copies the PARENT kind/name, derived from this node's kind, with --goal-file", async () => {
    ensureClipboardStub();
    const spy = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue(undefined);
    renderSection({
      kind: "plan",
      name: "04-13",
      status: "Culled",
      parentName: "04-dash",
    });
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Rescope parent" }));
    });
    // plan's parent kind is "phase" (04-13's parentName is the phase name).
    expect(spy).toHaveBeenCalledWith("tide rescope phase/04-dash --goal-file <edited.md>");
  });

  it("a Culled milestone's 'Rescope parent' targets project/{parentName}", async () => {
    ensureClipboardStub();
    const spy = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue(undefined);
    renderSection({
      kind: "milestone",
      name: "ship-v1",
      status: "Culled",
      parentName: "my-project",
    });
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Rescope parent" }));
    });
    expect(spy).toHaveBeenCalledWith("tide rescope project/my-project --goal-file <edited.md>");
  });
});
