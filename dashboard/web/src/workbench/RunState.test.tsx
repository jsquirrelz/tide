import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import RunStateLabel, { RunCauseNote, runAge, runLabel } from "./RunState";
import type { RunState } from "../lib/api";

it("names each state in plain words and falls back to what the server reported", () => {
  expect((["Failed", "NeedsYou", "Running", "Waiting", "Accepted", "Superseded"] as const).map(run => runLabel(run, "raw")))
    .toEqual(["Failed", "Needs you", "Running", "Waiting", "Accepted", "Replaced"]);
  expect(runLabel(undefined, "TaskAcceptancePending")).toBe("TaskAcceptancePending");
  expect(runLabel("Paused" as RunState, "raw")).toBe("Paused");
  expect(runLabel(undefined, "")).toBe("Unknown");
});
it("does not rely on colour: every state has its own mark, hidden from assistive technology", () => {
  const marks = (["Failed", "NeedsYou", "Running", "Waiting", "Accepted", "Superseded"] as const).map(run => {
    const view = render(<RunStateLabel run={run} state="raw" />);
    const mark = view.container.querySelector("[aria-hidden=true]")!.textContent;
    view.unmount();
    return mark;
  });
  expect(new Set(marks).size).toBe(6);
});
it("shows how long ago a run last did work", () => {
  const now = Date.parse("2026-12-26T14:35:00Z");
  expect(runAge("2026-12-26T14:34:40Z", now)).toBe("just now");
  expect(runAge("2026-12-26T14:05:00Z", now)).toBe("30m ago");
  expect(runAge("2026-12-26T05:35:07Z", now)).toBe("8h ago");
  expect(runAge("2026-12-23T14:35:00Z", now)).toBe("3d ago");
  expect([runAge(undefined, now), runAge("invalid", now)]).toEqual(["", ""]);
});
it("states what stopped, why, and leads to it", () => {
  const select = vi.fn(), project = { name: "p", namespace: "ns", uid: "p-uid" };
  render(<RunCauseNote run="Failed" project={project} onSelect={select} cause={{ kind: "Task", name: "task-e2249", uid: "task-uid", title: "engine", reason: "TaskExecutorFailed", message: "Attempt 2 failed. Replace revision 1 with tide rescope stage/root" }} />);
  const note = screen.getByRole("status", { name: "Why this run stopped" });
  expect(note).toHaveTextContent("Failed");
  expect(note).toHaveTextContent("engine");
  expect(note).toHaveTextContent("tide rescope stage/root");
  fireEvent.click(screen.getByRole("button", { name: "Show Task" }));
  expect(select).toHaveBeenCalledWith({ resource: { project, kind: "Task", name: "task-e2249", uid: "task-uid" } });
});
