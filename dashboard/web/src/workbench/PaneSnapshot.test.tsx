import { act, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { PaneSnapshot } from "./Workbench";
import { adaptProject } from "./readModel";
import { projectSelection } from "./identity";
import type { ProjectSnapshot } from "./useProjectSnapshot";
import fixture from "./__fixtures__/project.json";
import type { ProjectDetail } from "../lib/api";

afterEach(() => { vi.unstubAllGlobals(); });
const model = adaptProject(fixture as ProjectDetail);
const a = model.root.key.project;
const b = { ...a, namespace: "another", uid: "another-uid" };
const sharedA: ProjectSnapshot = { scope: a, source: "fixture", state: "current", data: model };
const sharedB: ProjectSnapshot = { scope: b, source: "fixture", state: "current", data: { ...model, root: { ...model.root, key: { ...model.root.key, project: b, uid: b.uid } } } };

it("keeps pinned content mounted through shared Project changes and releases the read on unpin", async () => {
  let release!: (value: unknown) => void;
  const fetcher = vi.fn().mockImplementationOnce(() => new Promise(resolve => { release = resolve; }))
    .mockResolvedValueOnce({ ok: true, json: async () => ({ projectUid: a.uid, namespace: a.namespace, scopes: [{ kind: "Project", name: a.name, uid: a.uid, state: "Running", conditions: [] }] }) });
  vi.stubGlobal("fetch", fetcher);
  const child = (snapshot: ProjectSnapshot | null) => snapshot?.data ? <div data-testid="content">{snapshot.data.root.key.uid}</div> : <p>{snapshot?.error ?? "Loading"}</p>;
  const view = render(<PaneSnapshot current={projectSelection(a)} pinned shared={sharedA} refresh={0}>{child}</PaneSnapshot>);
  const content = screen.getByTestId("content");
  view.rerender(<PaneSnapshot current={projectSelection(a)} pinned shared={sharedB} refresh={0}>{child}</PaneSnapshot>);
  expect(screen.getByTestId("content")).toBe(content);
  expect(content).toHaveTextContent(a.uid);
  expect(fetcher.mock.calls[0][1].signal.aborted).toBe(false);
  await act(async () => release({ ok: true, json: async () => fixture }));
  await waitFor(() => expect(fetcher).toHaveBeenCalledTimes(2));
  expect(screen.getByTestId("content")).toBe(content);
  view.rerender(<PaneSnapshot current={projectSelection(b)} pinned={false} shared={sharedB} refresh={0}>{child}</PaneSnapshot>);
  expect(screen.getByTestId("content")).toHaveTextContent(b.uid);
  expect(fetcher.mock.calls[0][1].signal.aborted).toBe(true);
});

it("shows a pin's read failure without borrowing another Project snapshot", async () => {
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok: false, status: 503 }));
  render(<PaneSnapshot current={projectSelection(a)} pinned shared={sharedB} refresh={0}>{snapshot => <p>{snapshot?.error ?? snapshot?.data?.root.key.uid ?? "Loading"}</p>}</PaneSnapshot>);
  await screen.findByText("Project snapshot failed (HTTP 503)");
  expect(screen.queryByText(b.uid)).not.toBeInTheDocument();
});
