/*
 * ArtifactViewer.test.tsx (plan 37-05 Task 2)
 *
 *   Covers the four behaviors from the plan:
 *     1. available — role=tablist strip, first *.md selected, JSON tab
 *        renders pretty-printed content.
 *     2. XSS + href safety — raw HTML stays escaped (no <script> node),
 *        javascript:-scheme links are sanitized (Assumption A2).
 *     3. five typed states with LOCKED copy + correct retry affordances.
 *     4. bounded 10s polling while gate-parked + absent; stops on
 *        available and on unmount.
 *
 *   fetchNodeArtifacts is mocked so each test drives the wire state
 *   deterministically without a real backend.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";

// Mock the fetch layer BEFORE importing the component so vi intercepts it.
vi.mock("../lib/api", () => ({
  fetchNodeArtifacts: (...args: unknown[]) => mockFetch(...args),
}));

const mockFetch = vi.fn();

import ArtifactViewer from "./ArtifactViewer";

afterEach(() => {
  cleanup();
  mockFetch.mockReset();
  vi.restoreAllMocks();
});

describe("simultaneous workbench artifact reads", () => {
  const task = {
    kind: "task", name: "first", project: "workflow", namespace: "demo",
    projectUid: "project-1", scopeUid: "task-1", gateParked: false,
  };

  it("shares a pending read across panes and releases it with the last pane", () => {
    mockFetch.mockImplementation(() => new Promise(() => {}));
    const evidence = render(<ArtifactViewer {...task} />);
    const deliverables = render(<ArtifactViewer {...task} />);
    expect(mockFetch).toHaveBeenCalledTimes(1);
    const signal = mockFetch.mock.calls[0][4].signal;
    evidence.unmount();
    expect(signal.aborted).toBe(false);
    deliverables.unmount();
    expect(signal.aborted).toBe(true);
    render(<ArtifactViewer {...task} />);
    expect(mockFetch).toHaveBeenCalledTimes(2);
  });

  it("never reuses a settled response or shares across immutable identities", async () => {
    mockFetch.mockResolvedValue({ state: "absent", files: [] });
    render(<ArtifactViewer {...task} />);
    await screen.findByTestId("artifact-state-absent");
    render(<ArtifactViewer {...task} />);
    render(<ArtifactViewer {...task} projectUid="project-2" />);
    render(<ArtifactViewer {...task} scopeUid="task-2" />);
    render(<ArtifactViewer {...task} namespace="other" />);
    await waitFor(() => expect(screen.getAllByTestId("artifact-state-absent")).toHaveLength(5));
    expect(mockFetch).toHaveBeenCalledTimes(5);
  });
});

describe("ArtifactViewer (Test 1) — available: tabs + markdown/JSON rendering", () => {
  it("renders a tablist of both files, first *.md selected, and pretty-prints the JSON tab", async () => {
    mockFetch.mockResolvedValue({
      state: "available",
      branch: "tide/run",
      commitSHA: "abc123",
      files: [
        {
          name: "MILESTONE.md",
          path: "MILESTONE.md",
          content: "# The Title\n\nbody text here",
          sizeBytes: 26,
        },
        {
          name: "children/phase-1.json",
          path: "children/phase-1.json",
          content: '{"wave":1}',
          sizeBytes: 10,
        },
      ],
    });

    render(
      <ArtifactViewer kind="milestone" name="m1" project="p1" gateParked={false} />,
    );

    const tablist = await screen.findByRole("tablist");
    // Both file names present, children/ prefix shown verbatim.
    expect(
      within(tablist).getByRole("tab", { name: "MILESTONE.md" }),
    ).toBeInTheDocument();
    expect(
      within(tablist).getByRole("tab", { name: "children/phase-1.json" }),
    ).toBeInTheDocument();

    // First *.md selected by default → rendered markdown heading is present.
    expect(screen.getByRole("heading", { name: "The Title" })).toBeInTheDocument();

    // Select the JSON tab → pretty-printed content in a pre block. Retries
    // the click: the component's "reset to first *.md" effect (dependency
    // [data]) is scheduled from the same async load() that populated
    // `data`, and in the jsdom test environment its passive-effect flush
    // can still be pending when this synchronous click fires, occasionally
    // reverting the click's setSelected back to index 0 a tick later (never
    // observable in a real browser — a human can't click within a single
    // microtask of the fetch resolving). Re-clicking until aria-selected
    // sticks converges once that one-time effect has actually settled.
    const jsonTab = within(tablist).getByRole("tab", {
      name: "children/phase-1.json",
    });
    await waitFor(() => {
      if (jsonTab.getAttribute("aria-selected") !== "true") {
        fireEvent.click(jsonTab);
      }
      expect(jsonTab).toHaveAttribute("aria-selected", "true");
    });
    const pre = await screen.findByTestId("artifact-json");
    expect(pre.tagName.toLowerCase()).toBe("pre");
    expect(pre.textContent).toContain('"wave": 1');
  });
});

describe("ArtifactViewer (Test 2) — XSS + href safety (A2)", () => {
  it("escapes raw HTML and sanitizes javascript: links", async () => {
    mockFetch.mockResolvedValue({
      state: "available",
      files: [
        {
          name: "hostile.md",
          path: "hostile.md",
          content:
            "<script>window.__pwned = true</script>\n\n[click me](javascript:alert(1))",
          sizeBytes: 60,
        },
      ],
    });

    render(
      <ArtifactViewer kind="phase" name="ph1" project="p1" gateParked={false} />,
    );

    await screen.findByTestId("artifact-state-available");

    // No script element injected into the DOM.
    expect(document.querySelector("script")).toBeNull();
    // No anchor carries a javascript: href.
    const anchors = Array.from(document.querySelectorAll("a"));
    expect(
      anchors.every(
        (a) => !(a.getAttribute("href") ?? "").toLowerCase().startsWith("javascript:"),
      ),
    ).toBe(true);
  });
});

describe("ArtifactViewer (Test 3) — five typed states with locked copy", () => {
  async function renderState(
    wire: Record<string, unknown>,
    gateParked: boolean,
  ) {
    mockFetch.mockResolvedValue(wire);
    render(
      <ArtifactViewer kind="milestone" name="m1" project="p1" gateParked={gateParked} />,
    );
  }

  it("absent + gateParked → materializing copy", async () => {
    await renderState({ state: "absent", files: [] }, true);
    expect(await screen.findByText("Artifacts materializing")).toBeInTheDocument();
    expect(screen.getByTestId("artifact-state-materializing")).toBeInTheDocument();
  });

  it("absent + not gateParked → absent copy with Check again", async () => {
    await renderState({ state: "absent", files: [] }, false);
    expect(
      await screen.findByText("Artifacts not available for this run"),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Check again" })).toBeInTheDocument();
  });

  it("no-git → no-git copy, NO retry button", async () => {
    await renderState({ state: "no-git", files: [] }, false);
    expect(await screen.findByText("No git remote configured")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Retry" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Check again" })).toBeNull();
  });

  it("error → error copy with Retry", async () => {
    await renderState({ state: "error", files: [], error: "boom" }, false);
    expect(await screen.findByText("Couldn't fetch artifacts")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Retry" })).toBeInTheDocument();
  });

  it("0-byte file → empty-artifact copy", async () => {
    await renderState(
      {
        state: "available",
        files: [{ name: "EMPTY.md", path: "EMPTY.md", content: "", sizeBytes: 0 }],
      },
      false,
    );
    expect(await screen.findByText("This artifact is empty.")).toBeInTheDocument();
  });
});

describe("ArtifactViewer (Test 4) — bounded 10s polling", () => {
  const advance = (milliseconds: number) => act(async () => {
    await vi.advanceTimersByTimeAsync(milliseconds);
  });
  afterEach(() => { vi.useRealTimers(); });

  it("re-fetches every 10s while materializing, stops on available", async () => {
    vi.useFakeTimers();
    mockFetch.mockResolvedValue({ state: "absent", files: [] });

    render(
      <ArtifactViewer kind="milestone" name="m1" project="p1" gateParked={true} />,
    );

    // Flush the mount fetch.
    await advance(0);
    expect(mockFetch).toHaveBeenCalledTimes(1);

    // One poll tick.
    await advance(10_000);
    expect(mockFetch).toHaveBeenCalledTimes(2);

    // Next tick resolves available → polling must stop.
    mockFetch.mockResolvedValue({
      state: "available",
      files: [{ name: "M.md", path: "M.md", content: "# ok", sizeBytes: 4 }],
    });
    await advance(10_000);
    expect(screen.getByTestId("artifact-state-available")).toBeInTheDocument();
    const callsAtAvailable = mockFetch.mock.calls.length;

    await advance(30_000);
    expect(mockFetch).toHaveBeenCalledTimes(callsAtAvailable);
  });

  it("stops polling on unmount", async () => {
    vi.useFakeTimers();
    mockFetch.mockResolvedValue({ state: "absent", files: [] });

    const { unmount } = render(
      <ArtifactViewer kind="milestone" name="m1" project="p1" gateParked={true} />,
    );
    await advance(0);
    expect(mockFetch).toHaveBeenCalledTimes(1);

    unmount();
    await advance(30_000);
    expect(mockFetch).toHaveBeenCalledTimes(1);
  });
});


describe("native artifact evidence", () => {
  it("switches duplicate output paths with exact per-attempt provenance", async () => {
    const reference = { commit: "executor-commit", path: "out.json", sha256: "executor-hash", sourceUID: "task-uid", executionID: "executor-attempt" };
    mockFetch.mockResolvedValue({ state: "available", source: "retained-workspace", scopeState: "TaskAcceptancePending", branch: "tide/run", files: [
      { name: "out.json", path: "out.json", content: '{"role":"executor"}', sizeBytes: 19, reference, evidence: "Executor output" },
      { name: "out.json", path: "out.json", content: '{"role":"check"}', sizeBytes: 16, reference: { ...reference, commit: "check-commit", sha256: "check-hash", executionID: "check-attempt" }, evidence: "Independent check output" },
    ] });
    render(<ArtifactViewer kind="task" name="t" project="p" gateParked={false} />);
    const tab = await screen.findByRole("tab", { name: "Independent check output · out.json" });
    await waitFor(() => {
      fireEvent.click(tab);
      expect(tab).toHaveAttribute("aria-selected", "true");
    });
    expect(screen.getByText("check-commit")).toBeInTheDocument();
    expect(screen.getByText("check-hash")).toBeInTheDocument();
    expect(screen.getByText("check-attempt")).toBeInTheDocument();
    expect(screen.getByText("TaskAcceptancePending")).toBeInTheDocument();
    expect(screen.queryByText("Accepted artifact")).toBeNull();
    expect(screen.getByTestId("artifact-json").textContent).toContain('"role": "check"');
    fireEvent.keyDown(tab, { key: "ArrowLeft" });
    expect(screen.getByText("executor-commit")).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "Executor output · out.json" })).toHaveFocus();
  });

  it("offers exact binary bytes without rendering them as markup", async () => {
    mockFetch.mockResolvedValue({ state: "available", source: "retained-workspace", scopeState: "Accepted", files: [
      { name: "result.bin", path: "result.bin", content: "AP8=", encoding: "base64", sizeBytes: 2, evidence: "Accepted artifact" },
    ] });
    render(<ArtifactViewer kind="task" name="t" project="p" gateParked={false} />);
    const link = await screen.findByRole("link", { name: "Download exact bytes" });
    expect(link).toHaveAttribute("href", "data:application/octet-stream;base64,AP8=");
    expect(link).toHaveAttribute("download", "result.bin");
    expect(screen.getByText("Binary artifact · 2 bytes")).toBeInTheDocument();
    expect(screen.queryByText("AP8=")).toBeNull();
  });
});
