import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import DockLayout from "./DockLayout";
import { layoutKey, type Pane } from "./layout";
import type { WorkbenchSelection } from "./identity";

const project = { namespace: "stage-first", name: "original-run", uid: "original-project-uid" };
const original: WorkbenchSelection = { resource: { project, kind: "Task", name: "original-task", uid: "original-task-uid" } };
function mount() {
  return render(<DockLayout render={pane => <p>{pane.pin?.resource.uid ?? "following"}</p>} scopeLabel={(pane: Pane, setPin) => <button aria-label={`${pane.pin ? "Unpin" : "Pin"} ${pane.type}`} onClick={() => setPin(pane.pin ? undefined : original)}>{pane.pin?.resource.name ?? "Following"}</button>} />);
}
beforeEach(() => {
  localStorage.clear();
});
afterEach(cleanup);

describe("pane pins in persistent dock state", () => {
  it("retains the original source through movement, presets and remount", () => {
    const first = mount();
    fireEvent.click(screen.getByRole("button", { name: "Pin logs" }));
    fireEvent.click(screen.getByRole("button", { name: "Move logs earlier" }));
    expect(screen.getByRole("button", { name: "Unpin logs" })).toHaveTextContent("original-task");
    fireEvent.click(screen.getByRole("button", { name: "Layout" }));
    fireEvent.click(screen.getByRole("button", { name: "Monitor" }));
    const stored = JSON.parse(localStorage.getItem(layoutKey)!);
    expect(stored.panes.find((pane: Pane) => pane.id === "pane-3").pin).toEqual(original);
    first.unmount();
    mount();
    expect(screen.getByRole("button", { name: "Unpin workflow" })).toHaveTextContent("original-task");
  });
  it("restores the saved pin after explicit unpinning and keeps it through reset", () => {
    mount();
    fireEvent.click(screen.getByRole("button", { name: "Pin logs" }));
    fireEvent.click(screen.getByRole("button", { name: "Layout" }));
    fireEvent.change(screen.getByLabelText("Local layout name"), { target: { value: "original-source" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    fireEvent.click(screen.getByRole("button", { name: "Unpin logs" }));
    expect(screen.getByRole("button", { name: "Pin logs" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Restore" }));
    expect(screen.getByRole("button", { name: "Unpin logs" })).toHaveTextContent("original-task");
    fireEvent.click(screen.getByRole("button", { name: "Reset" }));
    expect(screen.getByRole("button", { name: "Unpin logs" })).toHaveTextContent("original-task");
  });
});
