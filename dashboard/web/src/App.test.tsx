/*
 * App.test.tsx (plan 15-07) — UI-SPEC Validation Contract (App row).
 *
 *   Extends App integration spec with assertions required by UI-SPEC C4:
 *     1. Right pane defaults to RunningWavesView when selectedPlan === null
 *        (the old "Select a plan to view its execution DAG" empty-state string is GONE).
 *     2. Clicking a wave card swaps the pane to ExecutionDAGView + sets #/plan/<name>.
 *     3. The All waves button (execution-pane-all-waves) returns to the aggregate
 *        view and clears the hash.
 *
 *   Mocking strategy: stub heavy I/O + @xyflow/react so App's body branching
 *   is testable without a full browser/DOM layout environment.
 *
 *   - useProjects: returns a single project so App enters the two-column grid.
 *   - useTasks / useTaskDetail: return null (no plan data needed for navigation tests).
 *   - @xyflow/react: return minimal mocks so PlanningDAGView/ExecutionDAGView mount.
 *   - EventSource: FakeEventSource seam (established multi-file pattern).
 *   - RunningWavesView: uses initialSnapshot=[] via its SSE seam to avoid
 *     pre-snapshot spinner blocking the test assertions. We pass a project name
 *     that maps to a FakeEventSource that emits a good snapshot.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";

// ── @xyflow/react stub — must be defined BEFORE the App import ───────────────
vi.mock("@xyflow/react", async () => {
  const actual =
    await vi.importActual<typeof import("@xyflow/react")>("@xyflow/react");
  return {
    ...actual,
    useNodesInitialized: () => true,
  };
});

// ── Hook stubs ────────────────────────────────────────────────────────────────
vi.mock("./lib/projects", () => ({
  useProjects: vi.fn(),
}));

vi.mock("./lib/tasks", () => ({
  useTasks: vi.fn(),
  useTaskDetail: vi.fn(),
  projectEventsURL: (name: string | null) =>
    name ? `/api/v1/projects/${name}/events` : "/dev/null/no-project",
}));

import App from "./App";
import { useProjects } from "./lib/projects";
import { useTasks, useTaskDetail } from "./lib/tasks";

// jsdom does not implement window.matchMedia (Header.tsx:25 uses it for
// theme detection). Provide a minimal stub so Header mounts without error.
Object.defineProperty(window, "matchMedia", {
  writable: true,
  value: (query: string) => ({
    matches: false,
    media: query,
    onchange: null,
    addListener: vi.fn(),
    removeListener: vi.fn(),
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
    dispatchEvent: vi.fn(),
  }),
});

// ── FakeEventSource seam (established pattern from dag-views.test.tsx) ────────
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
  _emitNamed(type: string, data: string) {
    const evt = new MessageEvent(type, { data });
    this.listeners.get(type)?.forEach((fn) => fn(evt));
  }
}

// ── Helpers ───────────────────────────────────────────────────────────────────

/** Stub fetch to return a project payload (needed for PlanningDAGView refetch). */
function stubFetchOK<T>(payload: T) {
  vi.stubGlobal(
    "fetch",
    vi.fn().mockResolvedValue({
      ok: true,
      status: 200,
      json: async () => payload,
    }) as unknown as typeof fetch,
  );
}

/**
 * Stub fetch to resolve `payloads` in order (the last entry repeats for any
 * call beyond the array length), recording every requested URL string so
 * callers can isolate a specific endpoint's call count (62-18 gap closure —
 * App's own namespace-qualified detail fetch vs. PlanningDAGView's
 * unqualified one hit the SAME URL prefix with different query strings).
 */
function stubFetchSequence<T>(payloads: T[]): string[] {
  const urls: string[] = [];
  let call = 0;
  vi.stubGlobal(
    "fetch",
    vi.fn().mockImplementation((url: string) => {
      urls.push(url);
      const payload = payloads[Math.min(call, payloads.length - 1)];
      call += 1;
      return Promise.resolve({
        ok: true,
        status: 200,
        json: async () => payload,
      });
    }) as unknown as typeof fetch,
  );
  return urls;
}

/** The minimal project detail fetch uses empty hierarchy — layout still renders. */
const EMPTY_PROJECT_DETAIL = {
  name: "test-project",
  namespace: "default",
  phase: "Running",
  activeMilestoneCount: 0,
  budget: { capCents: 0, currentSpend: 0, withinBudget: true },
  milestones: [],
  phases: [],
  plans: [],
};

/** Stub useProjects to return a single project (enters two-column grid branch). */
function stubProjects() {
  (useProjects as ReturnType<typeof vi.fn>).mockReturnValue({
    projects: [{ name: "test-project", namespace: "default", phase: "Running" }],
    loading: false,
    error: null,
    refetch: vi.fn(),
  });
}

/** Stub useTasks / useTaskDetail to return null (no plan selected initially). */
function stubTasksNull() {
  (useTasks as ReturnType<typeof vi.fn>).mockReturnValue(null);
  (useTaskDetail as ReturnType<typeof vi.fn>).mockReturnValue({
    task: null,
    loading: false,
    error: null,
  });
}

/** A minimal running wave to emit via SSE so RunningWavesView shows cards. */
const RUNNING_WAVE_PAYLOAD = JSON.stringify({
  waves: [
    {
      planName: "nav-target-plan",
      waveIndex: 0,
      tasks: [{ name: "t1", status: "Running" }],
    },
  ],
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  FakeEventSource.instances = [];
  // Reset hash after each test.
  history.replaceState(null, "", "/");
});

beforeEach(() => {
  FakeEventSource.instances = [];
  vi.stubGlobal("EventSource", FakeEventSource as unknown as typeof EventSource);
  stubProjects();
  stubTasksNull();
  stubFetchOK(EMPTY_PROJECT_DETAIL);
});

// ── Test 1: right pane defaults to RunningWavesView; old string is gone ───────

describe("App — Test 1: right pane default (UI-SPEC C4, D-13)", () => {
  it("RunningWavesView mounts as the right-pane default when selectedPlan is null", async () => {
    render(<App />);

    await waitFor(() => {
      // running-waves-view is the right-pane default; it starts in spinner state
      // because no SSE snapshot has arrived yet.
      expect(document.querySelector('[data-testid="running-waves-view"]')).not.toBeNull();
    });
  });

  it("the old 'Select a plan to view its execution DAG' string is absent", async () => {
    render(<App />);

    await waitFor(() => {
      expect(document.querySelector('[data-testid="running-waves-view"]')).not.toBeNull();
    });

    // The literal old empty-state string must be gone (regression guard).
    expect(
      screen.queryByText("Select a plan to view its execution DAG"),
    ).toBeNull();
  });
});

// ── Helper: emit a waves.snapshot to all project-events SSE instances ─────────
//
// Multiple components subscribe to the same project-events URL (PlanningDAGView,
// RunningWavesView, useTasks, useTaskDetail) through one shared EventSource.
// emitToAll broadcasts to every FakeEventSource instance that matches the
// project URL, so it holds however many instances a test leaves behind.
function emitToAll(type: string, data: string) {
  FakeEventSource.instances
    .filter((e) => e.url.includes("test-project"))
    .forEach((e) => e._emitNamed(type, data));
}

// ── Test 2: card click swaps pane to ExecutionDAGView + sets hash ─────────────

describe("App — Test 2: wave card click → ExecutionDAGView + hash (UI-SPEC C4, D-16)", () => {
  it("clicking a wave card selects the plan, mounts ExecutionDAGView, and sets #/plan/<name>", async () => {
    (useTasks as ReturnType<typeof vi.fn>).mockReturnValue({
      planName: "nav-target-plan",
      tasks: [],
      activeDispatchWave: null,
    });

    render(<App />);

    // Wait for the right-pane default to render.
    await waitFor(() => {
      expect(document.querySelector('[data-testid="running-waves-view"]')).not.toBeNull();
    });

    // Wait until at least one SSE connection to the project-events URL exists.
    // (The selectedProject default effect is async; connections may not exist on
    // the first render tick. RunningWavesView and PlanningDAGView both subscribe.)
    await waitFor(() => {
      expect(
        FakeEventSource.instances.some((e) => e.url.includes("test-project")),
      ).toBe(true);
    });

    // Emit a waves.snapshot to all matching EventSource instances so RunningWavesView
    // shows a card (multi-subscriber pattern — each component owns its instance).
    act(() => { emitToAll("waves.snapshot", RUNNING_WAVE_PAYLOAD); });

    // Wave card should now be visible.
    await waitFor(() => {
      expect(
        document.querySelector('[data-testid="wave-card-nav-target-plan-0"]'),
      ).not.toBeNull();
    });

    // Click the card.
    act(() => {
      fireEvent.click(
        document.querySelector('[data-testid="wave-card-nav-target-plan-0"]')!,
      );
    });

    // After click: ExecutionDAGView should be present, RunningWavesView should be gone.
    await waitFor(() => {
      expect(
        document.querySelector('[data-testid="execution-dag-view"]'),
      ).not.toBeNull();
      expect(
        document.querySelector('[data-testid="running-waves-view"]'),
      ).toBeNull();
    });

    // Hash should be set to #/plan/nav-target-plan.
    expect(window.location.hash).toBe("#/plan/nav-target-plan");
  });
});

// ── Test 3: All waves button returns to aggregate and clears hash ─────────────

describe("App — Test 3: All waves button → aggregate + cleared hash (UI-SPEC C4)", () => {
  it("All waves button returns the pane to RunningWavesView and clears the URL hash", async () => {
    (useTasks as ReturnType<typeof vi.fn>).mockReturnValue({
      planName: "nav-target-plan",
      tasks: [],
      activeDispatchWave: null,
    });

    render(<App />);

    await waitFor(() => {
      expect(document.querySelector('[data-testid="running-waves-view"]')).not.toBeNull();
    });

    // Wait for SSE connections to be established.
    await waitFor(() => {
      expect(
        FakeEventSource.instances.some((e) => e.url.includes("test-project")),
      ).toBe(true);
    });

    // Emit snapshot to all instances so card is visible.
    act(() => { emitToAll("waves.snapshot", RUNNING_WAVE_PAYLOAD); });

    await waitFor(() => {
      expect(
        document.querySelector('[data-testid="wave-card-nav-target-plan-0"]'),
      ).not.toBeNull();
    });

    // Navigate to a plan via card click.
    act(() => {
      fireEvent.click(
        document.querySelector('[data-testid="wave-card-nav-target-plan-0"]')!,
      );
    });

    // Wait for ExecutionDAGView.
    await waitFor(() => {
      expect(
        document.querySelector('[data-testid="execution-dag-view"]'),
      ).not.toBeNull();
    });

    // "All waves" button should be present.
    const allWavesBtn = document.querySelector(
      '[data-testid="execution-pane-all-waves"]',
    );
    expect(allWavesBtn).not.toBeNull();

    // Click All waves.
    act(() => {
      fireEvent.click(allWavesBtn!);
    });

    // Pane should return to the aggregate (RunningWavesView).
    await waitFor(() => {
      expect(
        document.querySelector('[data-testid="running-waves-view"]'),
      ).not.toBeNull();
      expect(
        document.querySelector('[data-testid="execution-dag-view"]'),
      ).toBeNull();
    });

    // Hash should be cleared.
    expect(window.location.hash).toBe("");
  });
});

// ── Test 4 (WR-06): ApproveStrip's rescopePark prop is actually WIRED ─────────
//
// 62-UI-SPEC §Component Contract 4's destructive-supersede copy shipped DEAD:
// the component supported `rescopePark`, its own unit tests exercised the prop,
// but App.tsx's sole `<ApproveStrip projectName={...} />` call site never passed
// it. Operators approving a rescope-parked node therefore saw the ordinary
// "Awaiting approval" copy for what is actually a destructive supersede. This
// test drives the REAL App composition (select a node → NodeDetailPanel →
// ApproveStrip) rather than re-rendering the component by hand, which is the
// exact gap that let the prop ship dead.

const RESCOPE_PARKED_PROJECT_DETAIL = {
  ...EMPTY_PROJECT_DETAIL,
  milestones: [
    {
      name: "ms-rescoped",
      phase: "AwaitingApproval",
      blockingConditions: [
        {
          type: "RescopeHold",
          status: "True",
          reason: "RescopeInProgress",
          message: "Rescope in progress",
        },
      ],
    },
  ],
};

const ORDINARY_PARKED_PROJECT_DETAIL = {
  ...EMPTY_PROJECT_DETAIL,
  milestones: [
    { name: "ms-ordinary", phase: "AwaitingApproval", blockingConditions: [] },
  ],
};

async function selectMilestoneAndReadStrip() {
  render(<App />);

  const node = await screen.findByTestId("tide-node-milestone");
  await act(async () => {
    fireEvent.click(node);
  });

  const strip = await screen.findByTestId("approve-strip");
  expect(strip.textContent).toContain("Approve");
  return strip;
}

describe("App — Test 4: ApproveStrip rescopePark wiring (62-UI-SPEC C4, WR-06)", () => {
  it("a rescope-held gate-parked node renders the destructive supersede copy", async () => {
    stubFetchOK(RESCOPE_PARKED_PROJECT_DETAIL);

    const strip = await selectMilestoneAndReadStrip();

    expect(strip.textContent).toContain(
      "Approving replaces the old subtree",
    );
    expect(strip.textContent).not.toContain(
      "Awaiting approval — review the artifact above",
    );
  });

  it("an ordinary gate-parked node keeps the plain awaiting-approval copy", async () => {
    stubFetchOK(ORDINARY_PARKED_PROJECT_DETAIL);

    const strip = await selectMilestoneAndReadStrip();

    expect(strip.textContent).toContain("Awaiting approval");
    expect(strip.textContent).not.toContain(
      "Approving replaces the old subtree",
    );
  });
});

// ── Test 5: open-panel projectDetail refresh on a planning SSE event ──────────
//
// 62-18 gap closure (UAT MINOR finding): with a node detail panel open, a
// budget-envelope spec change and the controller-set BudgetExhausted
// condition never appeared until a full page reload plus a node re-click.
// App's own projectDetail fetch (namespace-qualified, feeds NodeDetailPanel's
// envelope figures + blocking-condition badges) is a one-shot per project
// selection with no SSE trigger. These tests pin the fix: App's detail fetch
// re-runs once per debounced planning-event burst.
//
// Discriminator: App's detail fetch is namespace-qualified
// (`/api/v1/projects/test-project?namespace=default`, per stubProjects'
// namespace "default"), while PlanningDAGView's own refetch of the same
// endpoint carries NO query string. Counting only `namespace=default` calls
// isolates App's fetch from PlanningDAGView's, which already refetches today.

describe("App — Test 5: SSE-driven projectDetail refresh for the open node panel (62-18 gap closure)", () => {
  it("makes exactly one namespace=default detail call on initial render", async () => {
    const urls = stubFetchSequence([EMPTY_PROJECT_DETAIL, EMPTY_PROJECT_DETAIL]);

    render(<App />);

    await waitFor(() => {
      expect(urls.filter((u) => u.includes("namespace=default")).length).toBe(
        1,
      );
    });
  });

  it("a phase.update planning SSE event produces a second namespace=default detail call after the debounce elapses", async () => {
    vi.useFakeTimers();
    try {
      const SECOND_DETAIL = { ...EMPTY_PROJECT_DETAIL, phase: "Succeeded" };
      const urls = stubFetchSequence([EMPTY_PROJECT_DETAIL, SECOND_DETAIL]);

      render(<App />);

      // Drain the initial mount fetches.
      await act(async () => {
        await vi.advanceTimersByTimeAsync(0);
      });
      expect(
        urls.filter((u) => u.includes("namespace=default")).length,
      ).toBe(1);

      // Wait until the project-events SSE connection exists (PlanningDAGView's
      // subscription — same async-default-selection timing as Test 2/3 above).
      await act(async () => {
        await vi.advanceTimersByTimeAsync(0);
      });
      expect(
        FakeEventSource.instances.some((e) => e.url.includes("test-project")),
      ).toBe(true);

      act(() => {
        emitToAll(
          "phase.update",
          JSON.stringify({ kind: "Phase", name: "04-dashboard" }),
        );
      });

      // Settle the 250ms debounce, then flush the resulting fetch's promise chain.
      await act(async () => {
        await vi.advanceTimersByTimeAsync(300);
      });
      await act(async () => {
        await vi.advanceTimersByTimeAsync(0);
      });

      expect(
        urls.filter((u) => u.includes("namespace=default")).length,
      ).toBe(2);
    } finally {
      vi.useRealTimers();
    }
  });
});

// ── Test 6: open PLAN panel's plan-check mirror refreshes on SSE too (WR-02) ──
//
// 62 review WR-02: the 62-18 fix re-ran only the projectDetail fetch on
// detailRefreshKey; the open plan-node panel is ALSO fed by planCheckDetail
// (the fetchPlan effect), which stayed keyed on [selectedNode,
// selectedNamespace] only — so the "Plan check: iteration N of M" mirror froze
// while the envelope/conditions sections of the same panel live-updated.
// Discriminator: fetchPlan's URL prefix `/api/v1/plans/` isolates it from
// every project-detail fetch.

const PLAN_NODE_PROJECT_DETAIL = {
  ...EMPTY_PROJECT_DETAIL,
  milestones: [{ name: "m1", phase: "Running", parent: "test-project" }],
  phases: [{ name: "ph1", phase: "Running", parent: "m1" }],
  plans: [{ name: "plan-1", phase: "Running", parent: "ph1" }],
};

describe("App — Test 6: SSE-driven planCheckDetail refresh for the open plan panel (62 WR-02)", () => {
  it("a planning SSE event re-runs the fetchPlan effect for the open plan node", async () => {
    const urls = stubFetchSequence([PLAN_NODE_PROJECT_DETAIL]);

    render(<App />);

    // Open the plan node's detail panel (kind-aware routing → fetchPlan).
    const planNode = await screen.findByTestId("tide-node-plan");
    await act(async () => {
      fireEvent.click(planNode);
    });
    await waitFor(() => {
      expect(urls.filter((u) => u.includes("/api/v1/plans/")).length).toBe(1);
    });

    // A settled planning-event burst must refresh the plan-check mirror's
    // payload, not just projectDetail.
    act(() => {
      emitToAll(
        "phase.update",
        JSON.stringify({ kind: "Phase", name: "ph1" }),
      );
    });

    await waitFor(
      () => {
        expect(urls.filter((u) => u.includes("/api/v1/plans/")).length).toBe(
          2,
        );
      },
      { timeout: 2000 },
    );
  });
});

// ── Test 7: transient refresh failure keeps the last-good detail (WR-03) ──────
//
// 62 review WR-03: with the SSE-driven refetch, the projectDetail effect runs
// many times per minute during an active run; its catch used to null
// projectDetail, so a single dropped request blanked the open panel and
// unmounted ApproveStrip under an operator mid-approval. A refresh failure
// must retain the last-good detail; only a selection change may clear it.

describe("App — Test 7: projectDetail retained on transient SSE-driven refresh failure (62 WR-03)", () => {
  it("keeps the open panel's ApproveStrip when the SSE-driven refetch fails", async () => {
    // App's own namespace-qualified detail calls: first succeeds, every
    // later one fails — the transient-refresh-failure scenario. The
    // predicate must ALSO require the /api/v1/projects/ prefix: the open
    // panel's ArtifactViewer fetch carries namespace=default too, and a
    // bare namespace match would reject THAT call instead of the refetch.
    // PlanningDAGView's unqualified refetch keeps succeeding throughout.
    const isAppDetailCall = (url: string) =>
      url.includes("/api/v1/projects/") && url.includes("namespace=default");
    let detailCalls = 0;
    vi.stubGlobal(
      "fetch",
      vi.fn().mockImplementation((url: string) => {
        if (isAppDetailCall(url)) {
          detailCalls += 1;
          if (detailCalls > 1) {
            return Promise.reject(new Error("transient refresh failure"));
          }
        }
        return Promise.resolve({
          ok: true,
          status: 200,
          json: async () => ORDINARY_PARKED_PROJECT_DETAIL,
        });
      }) as unknown as typeof fetch,
    );

    const strip = await selectMilestoneAndReadStrip();
    expect(strip.textContent).toContain("Awaiting approval");

    // Fire a planning event; the debounced refetch fails.
    act(() => {
      emitToAll(
        "phase.update",
        JSON.stringify({ kind: "Phase", name: "04-dashboard" }),
      );
    });
    await waitFor(
      () => {
        expect(detailCalls).toBe(2);
      },
      { timeout: 2000 },
    );
    // Flush the rejected fetch's catch + React's state update BEFORE
    // asserting — a bare waitFor(getByTestId) would succeed on its first
    // tick, before the (pre-fix) setProjectDetail(null) landed, and the
    // test would pass without guarding anything (the IN-04 trap).
    await act(async () => {
      await new Promise((r) => setTimeout(r, 50));
    });

    // Last-good detail must survive the failed refresh: the strip stays
    // mounted (gateParked still derives true from the retained payload).
    expect(screen.queryByTestId("approve-strip")).not.toBeNull();
  });
});

// ── Test 8: a fresh #/plan/<name> load reads the Plan only through its owner ──
//
// A #/plan/<name> link names a Plan, not its Project. On a fresh load the
// auto-default selects projects[0], which on a shared cluster can be another
// namespace's Project; reading the Plan against that namespace 404s. The Plan
// is read only once the selected Project's own detail lists it.

describe("App — Test 8: fresh #/plan/<name> load waits for the Plan's Project", () => {
  const OWNER = { name: "legacy-source", namespace: "tide-rb", phase: "Running" };
  const LISTED_FIRST = { name: "listed-first", namespace: "tide-other", phase: "Running" };
  const detail = (p: typeof OWNER, plans: string[]) => ({
    ...EMPTY_PROJECT_DETAIL,
    ...p,
    plans: plans.map((name) => ({ name, phase: "Running", parent: "ph1" })),
  });

  // Serves Plans only from the namespace that holds them, as the API does.
  function serveCluster() {
    const reads: { url: string; status: number }[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn().mockImplementation((url: string) => {
        let status = 200;
        let body: unknown = {};
        if (url.startsWith("/api/v1/plans/")) {
          if (url === "/api/v1/plans/stub-plan-1?namespace=tide-rb") {
            body = { name: "stub-plan-1", phase: "Running", tasks: [], activeDispatchWave: null };
          } else {
            status = 404;
            body = { error: "plan not found" };
          }
        } else if (url.startsWith("/api/v1/projects/legacy-source")) {
          body = detail(OWNER, ["stub-plan-1"]);
        } else if (url.startsWith("/api/v1/projects/listed-first")) {
          body = detail(LISTED_FIRST, []);
        }
        reads.push({ url, status });
        return Promise.resolve({ ok: status < 400, status, json: async () => body });
      }) as unknown as typeof fetch,
    );
    return reads;
  }

  beforeEach(async () => {
    const actual = await vi.importActual<typeof import("./lib/tasks")>("./lib/tasks");
    (useTasks as ReturnType<typeof vi.fn>).mockImplementation(actual.useTasks);
    (useProjects as ReturnType<typeof vi.fn>).mockReturnValue({
      projects: [LISTED_FIRST, OWNER],
      loading: false,
      error: null,
      refetch: vi.fn(),
    });
    history.replaceState(null, "", "/#/plan/stub-plan-1");
  });

  it("makes no 4xx read before and after the Plan's Project is picked", async () => {
    const reads = serveCluster();
    render(<App />);

    await waitFor(() => {
      expect(reads.some((r) => r.url === "/api/v1/projects/listed-first?namespace=tide-other")).toBe(true);
    });
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    expect(reads.filter((r) => r.url.startsWith("/api/v1/plans/"))).toEqual([]);

    fireEvent.click(screen.getByTestId("project-picker-trigger"));
    fireEvent.click(screen.getByRole("option", { name: "tide-rb/legacy-source" }));

    await waitFor(() => {
      expect(reads.filter((r) => r.url.startsWith("/api/v1/plans/"))).toEqual([
        { url: "/api/v1/plans/stub-plan-1?namespace=tide-rb", status: 200 },
      ]);
    });
    expect(reads.filter((r) => r.status >= 400)).toEqual([]);
  });
});
