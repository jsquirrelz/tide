/*
 * legacy-streams.test.tsx — same-origin SSE connection budget of the legacy page.
 *
 *   The legacy page's planning graph (PlanningDAGView), plan view (useTasks)
 *   and task detail (useTaskDetail) all follow the same project-events URL,
 *   with RunningWavesView replacing the plan view when no plan is open. Each
 *   once opened its own EventSource; with a log pane the page held enough
 *   same-origin streams to exhaust Chrome's HTTP/1.1 per-origin limit of six
 *   and stall navigations and fetches (A18 live workbench run). The page must
 *   hold one connection per distinct stream URL.
 *
 *   Unlike App.test.tsx, lib/tasks is NOT mocked: the real useTasks and
 *   useTaskDetail hooks subscribe beside the panes.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, waitFor } from "@testing-library/react";

vi.mock("@xyflow/react", async () => {
  const actual = await vi.importActual<typeof import("@xyflow/react")>("@xyflow/react");
  return { ...actual, useNodesInitialized: () => true };
});

vi.mock("../lib/projects", () => ({ useProjects: vi.fn() }));

import App from "../App";
import { useProjects } from "../lib/projects";

Object.defineProperty(window, "matchMedia", {
  writable: true,
  value: (query: string) => ({
    matches: false, media: query, onchange: null,
    addListener: vi.fn(), removeListener: vi.fn(),
    addEventListener: vi.fn(), removeEventListener: vi.fn(), dispatchEvent: vi.fn(),
  }),
});

class FakeEventSource {
  static instances: FakeEventSource[] = [];
  url: string;
  onopen: ((e: Event) => void) | null = null;
  onmessage: ((e: MessageEvent) => void) | null = null;
  onerror: ((e: Event) => void) | null = null;
  listeners = new Map<string, Set<(e: MessageEvent) => void>>();
  closed = false;
  constructor(url: string) {
    this.url = url;
    FakeEventSource.instances.push(this);
  }
  addEventListener(type: string, fn: (e: MessageEvent) => void) {
    let set = this.listeners.get(type);
    if (!set) { set = new Set(); this.listeners.set(type, set); }
    set.add(fn);
  }
  close() { this.closed = true; }
  _open() { this.onopen?.(new Event("open")); }
  _emitNamed(type: string, data: string) {
    const evt = new MessageEvent(type, { data });
    this.listeners.get(type)?.forEach((fn) => fn(evt));
  }
}

const EVENTS_URL = "/api/v1/projects/test-project/events";
const live = () => FakeEventSource.instances.filter((e) => !e.closed);
const eventStreams = () => FakeEventSource.instances.filter((e) => e.url === EVENTS_URL);

const PROJECT = {
  name: "test-project", namespace: "default", phase: "Running", activeMilestoneCount: 0,
  budget: { capCents: 0, currentSpend: 0, withinBudget: true },
  milestones: [], phases: [], plans: [],
};
const PLAN = { name: "p1", namespace: "default", phase: "Running", phaseRef: "ph1", tasks: [], activeDispatchWave: null };

beforeEach(() => {
  FakeEventSource.instances = [];
  vi.stubGlobal("EventSource", FakeEventSource as unknown as typeof EventSource);
  (useProjects as ReturnType<typeof vi.fn>).mockReturnValue({
    projects: [{ name: "test-project", namespace: "default", phase: "Running" }],
    loading: false, error: null, refetch: vi.fn(),
  });
  vi.stubGlobal("fetch", vi.fn().mockImplementation(async (url: string) => ({
    ok: true, status: 200,
    json: async () => (String(url).includes("/plans/") ? PLAN : PROJECT),
  })) as unknown as typeof fetch);
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  history.replaceState(null, "", "/");
});

describe("legacy page — one EventSource per stream URL", () => {
  it("planning graph, plan view and task detail share one project-events connection", async () => {
    history.replaceState(null, "", "/#/plan/p1");
    render(<App />);
    await waitFor(() => expect(document.querySelector('[data-testid="execution-pane-all-waves"]')).not.toBeNull());
    await waitFor(() => expect(eventStreams().length).toBeGreaterThan(0));

    expect(eventStreams()).toHaveLength(1);
    expect(live()).toHaveLength(1);
  });

  it("a RunningWavesView attached after the stream opened renders the last waves.snapshot", async () => {
    history.replaceState(null, "", "/#/plan/p1");
    render(<App />);
    await waitFor(() => expect(document.querySelector('[data-testid="execution-pane-all-waves"]')).not.toBeNull());
    await waitFor(() => expect(eventStreams().length).toBeGreaterThan(0));
    const stream = eventStreams()[0];
    act(() => {
      stream._open();
      stream._emitNamed("waves.snapshot", JSON.stringify({ waves: [{ planName: "p1", waveIndex: 0, tasks: [{ name: "t1", status: "Running" }] }] }));
    });

    act(() => { fireEvent.click(document.querySelector('[data-testid="execution-pane-all-waves"]')!); });

    await waitFor(() => expect(document.querySelector('[data-testid="wave-card-p1-0"]')).not.toBeNull());
    expect(eventStreams()).toHaveLength(1);
    expect(live()).toHaveLength(1);
  });
});
