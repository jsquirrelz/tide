/*
 * sse.test.ts (plan 04-16 Task 1)
 *
 *   Covers Tests 1-3 of the plan: useSSEStream + useTaskLog hooks +
 *   Last-Event-ID reconnect.
 *
 *   The hooks live in lib/sse.ts and use the browser-native EventSource
 *   constructor. We stub the constructor on globalThis so the test can
 *   pump synthetic events into the hook + assert cleanup/reconnect
 *   semantics without an actual SSE server.
 *
 *   Test 1 — useSSEStream: subscribes, receives messages, flips to
 *     "reconnecting" on error, closes on unmount (Pitfall 22 client side).
 *   Test 2 — useTaskLog: URL shape /api/v1/tasks/{name}/log; ring-buffer
 *     5000 line cap; oldest dropped first.
 *   Test 3 — Last-Event-ID reconnect: on error, the hook re-instantiates
 *     EventSource with the same URL (browser handles the Last-Event-ID
 *     header automatically per the WHATWG SSE spec).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, renderHook } from "@testing-library/react";

import {
  MAX_SSE_CONNECTIONS,
  MAX_SSE_EVENTS,
  SSE_PROJECT_EVENT_TYPES,
  openSSEConnectionCount,
  useSSEStream,
  useTaskLog,
} from "./sse";

it("allows a bounded callback consumer to disable duplicate event retention", () => {
  const received = vi.fn();
  const { result } = renderHook(() => useSSEStream("/test-logs", { retainEvents: false, onMessage: received }));
  act(() => FakeEventSource.instances.at(-1)!._emitMessage({ data: "line" }));
  expect(received).toHaveBeenCalledOnce();
  expect(result.current.events).toEqual([]);
  expect(result.current.totalReceived).toBe(1);
});

// FakeEventSource captures construction args and exposes hooks to pump
// open/message/error events from the test.
type FakeMessage = { data: string; lastEventId?: string };

class FakeEventSource {
  static instances: FakeEventSource[] = [];
  static constructorCalls: { url: string; init?: EventSourceInit }[] = [];

  url: string;
  init?: EventSourceInit;
  readyState = 0;
  closed = false;
  closeCalls = 0;

  onopen: ((e: Event) => void) | null = null;
  onmessage: ((e: MessageEvent) => void) | null = null;
  onerror: ((e: Event) => void) | null = null;
  // Named-event listeners registered via addEventListener — the real
  // EventSource fires these for `event: <name>` frames. The backend names
  // every project event (`project.update`, …), so the hook MUST bind here.
  listeners = new Map<string, Set<(e: MessageEvent) => void>>();

  constructor(url: string, init?: EventSourceInit) {
    this.url = url;
    this.init = init;
    FakeEventSource.constructorCalls.push({ url, init });
    FakeEventSource.instances.push(this);
  }

  addEventListener(type: string, fn: (e: MessageEvent) => void) {
    let set = this.listeners.get(type);
    if (!set) {
      set = new Set();
      this.listeners.set(type, set);
    }
    set.add(fn);
  }

  close() {
    this.closeCalls += 1;
    this.closed = true;
    this.readyState = 2;
  }

  // Test-only helpers
  _emitOpen() {
    this.readyState = 1;
    this.onopen?.(new Event("open"));
  }
  _emitMessage(msg: FakeMessage) {
    const evt = new MessageEvent("message", {
      data: msg.data,
      lastEventId: msg.lastEventId,
    });
    this.onmessage?.(evt);
  }
  // Dispatch a NAMED event (e.g. "project.update") to the addEventListener
  // handlers — mirrors the real EventSource routing the backend depends on.
  _emitNamed(type: string, msg: FakeMessage) {
    const evt = new MessageEvent(type, {
      data: msg.data,
      lastEventId: msg.lastEventId,
    });
    this.listeners.get(type)?.forEach((fn) => fn(evt));
  }
  _emitError() {
    this.readyState = 2;
    this.onerror?.(new Event("error"));
  }
}

beforeEach(() => {
  FakeEventSource.instances = [];
  FakeEventSource.constructorCalls = [];
  vi.stubGlobal("EventSource", FakeEventSource as unknown as typeof EventSource);
  vi.useFakeTimers();
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe("useSSEStream (Test 1)", () => {
  it("subscribes to URL, grows events on message, flips reconnecting on error, closes on unmount", () => {
    const { result, unmount } = renderHook(() =>
      useSSEStream("/api/v1/projects/p1/events"),
    );

    // One EventSource constructed with the right URL.
    expect(FakeEventSource.constructorCalls.length).toBe(1);
    expect(FakeEventSource.constructorCalls[0].url).toBe(
      "/api/v1/projects/p1/events",
    );

    const es = FakeEventSource.instances[0];

    // open → state "connected"
    act(() => es._emitOpen());
    expect(result.current.state).toBe("connected");

    // 3 messages → events array grows to 3.
    act(() => {
      es._emitMessage({ data: '{"hello":"a"}', lastEventId: "1" });
      es._emitMessage({ data: '{"hello":"b"}', lastEventId: "2" });
      es._emitMessage({ data: '{"hello":"c"}', lastEventId: "3" });
    });
    expect(result.current.events.length).toBe(3);
    expect(result.current.lastEventId).toBe(3);

    // error → "reconnecting"
    act(() => es._emitError());
    expect(result.current.state).toBe("reconnecting");

    // unmount → EventSource.close called exactly once on the active socket.
    // The reconnect path schedules a new EventSource; we count the close
    // calls across all spawned sockets together — total must be ≥ 1 and the
    // first socket must have been closed exactly once.
    unmount();
    expect(es.closeCalls).toBe(1);
  });

  // Live-update regression: the backend emits NAMED events
  // (`project.update`, `plan.create`, …), NOT unnamed `message` frames. The
  // hook MUST bind its handler to every named type via addEventListener or no
  // consumer ever receives data and nothing live-updates.
  it("fires onMessage + grows events for a NAMED event (project.update)", () => {
    const onMessage = vi.fn();
    const { result } = renderHook(() =>
      useSSEStream("/api/v1/projects/p-named/events", { onMessage }),
    );
    const es = FakeEventSource.instances[0];
    act(() => es._emitOpen());

    // The hook must have registered the handler for every project event type.
    for (const type of SSE_PROJECT_EVENT_TYPES) {
      expect(es.listeners.has(type)).toBe(true);
    }

    // Dispatch a named event — NOT an unnamed `message` frame.
    act(() =>
      es._emitNamed("project.update", {
        data: '{"kind":"Project","name":"p-named"}',
        lastEventId: "7",
      }),
    );

    expect(onMessage).toHaveBeenCalledTimes(1);
    expect(result.current.events.length).toBe(1);
    expect(result.current.totalReceived).toBe(1);
    expect(result.current.lastEventId).toBe(7);
  });

  // Empty url = disabled stream: no EventSource is constructed (used by
  // PlanningDAGView when no project is selected so tests / the idle state
  // don't spawn sockets or trip the reconnect loop).
  it("does NOT open a connection for an empty url", () => {
    renderHook(() => useSSEStream(""));
    expect(FakeEventSource.constructorCalls.length).toBe(0);
  });

  // CR-05 + WR-05 regression test: useSSEStream MUST cap its retained
  // MessageEvent buffer at MAX_SSE_EVENTS even when the consumer does NOT
  // attach an onMessage callback (i.e. some future "raw events" consumer
  // is added without its own cap). Without this, a long-lived SSE tab
  // leaked unbounded MessageEvent references — Pitfall 22 / T-04-D.
  it("caps events at MAX_SSE_EVENTS on overflow (CR-05 / WR-05 regression)", () => {
    const { result } = renderHook(() =>
      useSSEStream("/api/v1/projects/p-cap/events"),
    );
    const es = FakeEventSource.instances[0];
    act(() => es._emitOpen());

    // Push MAX_SSE_EVENTS + 500 events; buffer must be exactly MAX_SSE_EVENTS.
    const overflow = 500;
    const total = MAX_SSE_EVENTS + overflow;
    act(() => {
      for (let i = 0; i < total; i++) {
        es._emitMessage({ data: `evt-${i}`, lastEventId: String(i + 1) });
      }
    });

    // Cap holds — the array does NOT grow past MAX_SSE_EVENTS.
    expect(result.current.events.length).toBe(MAX_SSE_EVENTS);
    // Newest preserved (last event is evt-(total-1)).
    expect(result.current.events[result.current.events.length - 1].data).toBe(
      `evt-${total - 1}`,
    );
    // Oldest dropped (first kept event is evt-(overflow) since overflow items
    // were sliced off the head).
    expect(result.current.events[0].data).toBe(`evt-${overflow}`);
    // totalReceived is monotonic — independent of the buffer cap.
    expect(result.current.totalReceived).toBe(total);
    // lastEventId tracks the highest id seen.
    expect(result.current.lastEventId).toBe(total);
  });
});

describe("useTaskLog (Test 2)", () => {
  it("subscribes to /api/v1/tasks/{name}/log and ring-buffers at 5000 lines", () => {
    const { result } = renderHook(() => useTaskLog("t-007"));

    expect(FakeEventSource.constructorCalls[0].url).toBe(
      "/api/v1/tasks/t-007/log",
    );
    const es = FakeEventSource.instances[0];

    act(() => es._emitOpen());
    expect(result.current.state).toBe("connected");

    // Push 6000 lines; ring buffer caps at 5000; first 1000 must be dropped.
    act(() => {
      for (let i = 0; i < 6000; i++) {
        es._emitMessage({ data: `line-${i}`, lastEventId: String(i + 1) });
      }
    });

    expect(result.current.lines.length).toBe(5000);
    // Oldest dropped — first remaining line should be line-1000 (0..999 evicted).
    expect(result.current.lines[0]).toBe("line-1000");
    // Newest preserved.
    expect(result.current.lines[result.current.lines.length - 1]).toBe(
      "line-5999",
    );
  });
});

// DASH-04 (CR-01): the log stream must carry the Task's namespace so a pod
// outside "default" (tide-sample-medium/small) resolves. Without the query
// param the backend defaults to "default", NotFounds a live pod, and emits
// pod-gone. These pin the namespace threading + back-compat default shape.
describe("useTaskLog namespace threading (CR-01)", () => {
  it("appends ?namespace= to the log URL when a namespace is provided", () => {
    renderHook(() => useTaskLog("t-007", "tide-sample-medium"));

    expect(FakeEventSource.constructorCalls[0].url).toBe(
      "/api/v1/tasks/t-007/log?namespace=tide-sample-medium",
    );
  });

  it("URL-encodes both the task name and the namespace", () => {
    renderHook(() => useTaskLog("a b", "ns/x"));

    expect(FakeEventSource.constructorCalls[0].url).toBe(
      "/api/v1/tasks/a%20b/log?namespace=ns%2Fx",
    );
  });

  it("omits the query param (back-compat) when no namespace is provided", () => {
    renderHook(() => useTaskLog("t-007"));

    expect(FakeEventSource.constructorCalls[0].url).toBe(
      "/api/v1/tasks/t-007/log",
    );
  });

  it("reopens against the new namespace when it changes", () => {
    const { rerender } = renderHook(
      ({ ns }: { ns?: string }) => useTaskLog("t-007", ns),
      { initialProps: { ns: "default" as string | undefined } },
    );

    expect(FakeEventSource.constructorCalls[0].url).toBe(
      "/api/v1/tasks/t-007/log?namespace=default",
    );

    act(() => rerender({ ns: "tide-sample-small" }));

    expect(FakeEventSource.constructorCalls[1].url).toBe(
      "/api/v1/tasks/t-007/log?namespace=tide-sample-small",
    );
  });
});

// Plan 37-01 Task 1 — named terminal-event support on the task-log stream.
// The backend (cmd/dashboard/api/logs_sse.go) emits NAMED terminal frames
// (`pod-gone`, `error`, `idle-timeout`) then closes the stream. Before this
// plan the hook registered none of them, so a pod-gone frame silently fell
// through and EventSource auto-reconnected forever against a GC'd pod
// (DASH-04). These tests pin the terminal state machine + reconnect
// suppression.
describe("useTaskLog terminal events (Plan 37-01 Task 1)", () => {
  it("Test 1: a pod-gone frame sets state 'pod-gone' AND suppresses reconnect", () => {
    const { result } = renderHook(() => useTaskLog("t-pod-gone"));
    const es = FakeEventSource.instances[0];
    act(() => es._emitOpen());
    expect(result.current.state).toBe("connected");

    act(() => es._emitNamed("pod-gone", { data: "{}" }));
    expect(result.current.state).toBe("pod-gone");

    // Server closes the stream after the terminal frame — the browser fires
    // a transport error. Reconnect MUST NOT fire: no new EventSource, ever.
    const callsAfterTerminal = FakeEventSource.constructorCalls.length;
    act(() => es._emitError());
    act(() => vi.advanceTimersByTime(60_000));
    expect(FakeEventSource.constructorCalls.length).toBe(callsAfterTerminal);
    expect(result.current.state).toBe("pod-gone");
  });

  it("Test 2: an error frame sets 'stream-error'; reconnect() reopens + resets to connecting", () => {
    const { result } = renderHook(() => useTaskLog("t-err"));
    const es = FakeEventSource.instances[0];
    act(() => es._emitOpen());

    act(() => es._emitNamed("error", { data: '{"error":"boom"}' }));
    expect(result.current.state).toBe("stream-error");

    // No AUTOMATIC reconnect after a backend error frame.
    const callsAfterError = FakeEventSource.constructorCalls.length;
    act(() => es._emitError());
    act(() => vi.advanceTimersByTime(60_000));
    expect(FakeEventSource.constructorCalls.length).toBe(callsAfterError);

    // Manual reconnect() constructs a fresh EventSource + resets state.
    act(() => result.current.reconnect());
    expect(FakeEventSource.constructorCalls.length).toBe(callsAfterError + 1);
    expect(result.current.state).toBe("connecting");
  });

  it("Test 3: an idle-timeout frame maps to the idle-closed state (regression guard)", () => {
    const { result } = renderHook(() => useTaskLog("t-idle"));
    const es = FakeEventSource.instances[0];
    act(() => es._emitOpen());
    act(() => es._emitNamed("idle-timeout", { data: "{}" }));
    expect(result.current.state).toBe("idle-closed");
  });

  it("Test 4: a transport error with no prior terminal frame keeps auto-backoff + 'reconnecting'", () => {
    const { result } = renderHook(() => useTaskLog("t-recon"));
    const first = FakeEventSource.instances[0];
    act(() => first._emitOpen());

    act(() => first._emitError());
    expect(result.current.state).toBe("reconnecting");

    // Existing exponential-backoff loop still re-instantiates the stream.
    act(() => vi.advanceTimersByTime(2000));
    expect(FakeEventSource.constructorCalls.length).toBeGreaterThanOrEqual(2);
  });
});

describe("Last-Event-ID reconnect (Test 3)", () => {
  it("re-instantiates EventSource on error after backoff (browser-native Last-Event-ID)", () => {
    const { unmount } = renderHook(() =>
      useSSEStream("/api/v1/projects/p2/events"),
    );

    expect(FakeEventSource.constructorCalls.length).toBe(1);
    const first = FakeEventSource.instances[0];

    // Trigger error → schedule reconnect.
    act(() => first._emitError());

    // Advance scheduled reconnect timer.
    act(() => {
      vi.advanceTimersByTime(2000);
    });

    expect(FakeEventSource.constructorCalls.length).toBeGreaterThanOrEqual(2);
    // Reconnect to the same URL — browser auto-sends Last-Event-ID header.
    expect(
      FakeEventSource.constructorCalls[
        FakeEventSource.constructorCalls.length - 1
      ].url,
    ).toBe("/api/v1/projects/p2/events");

    unmount();
  });
});

// One EventSource per distinct stream URL for the whole SPA: Chrome's HTTP/1.1
// per-origin limit of six connections stalled same-origin navigations once the
// legacy page held a stream per pane (A18). Subscribers share, attach and
// detach without reopening, and a late subscriber still receives what its own
// connection would have delivered first.
describe("shared streams", () => {
  const live = () => FakeEventSource.instances.filter((e) => !e.closed);

  it("subscribers of one URL share one EventSource until the last detaches", () => {
    const a = vi.fn();
    const b = vi.fn();
    const first = renderHook(() => useSSEStream("/api/v1/projects/p/events", { onMessage: a }));
    const second = renderHook(() => useSSEStream("/api/v1/projects/p/events", { onMessage: b }));
    expect(FakeEventSource.constructorCalls).toHaveLength(1);
    const es = FakeEventSource.instances[0];
    act(() => es._emitOpen());
    expect(second.result.current.state).toBe("connected");
    act(() => es._emitNamed("task.update", { data: "{}", lastEventId: "4" }));
    expect(a).toHaveBeenCalledOnce();
    expect(b).toHaveBeenCalledOnce();

    first.unmount();
    expect(es.closeCalls).toBe(0);
    act(() => es._emitNamed("task.update", { data: "{}" }));
    expect(a).toHaveBeenCalledOnce();
    expect(b).toHaveBeenCalledTimes(2);
    second.unmount();
    expect(es.closeCalls).toBe(1);
    expect(openSSEConnectionCount()).toBe(0);
  });

  it("a late subscriber gets the latest snapshot frame, not the earlier events", () => {
    renderHook(() => useSSEStream("/api/v1/projects/late/events"));
    const es = FakeEventSource.instances[0];
    act(() => {
      es._emitOpen();
      es._emitNamed("waves.snapshot", { data: '{"waves":[1]}' });
      es._emitNamed("task.update", { data: '{"kind":"Task"}' });
      es._emitNamed("waves.snapshot", { data: '{"waves":[2]}' });
    });
    const late = vi.fn();
    const { result } = renderHook(() => useSSEStream("/api/v1/projects/late/events", { onMessage: late }));
    expect(FakeEventSource.constructorCalls).toHaveLength(1);
    expect(result.current.state).toBe("connected");
    expect(late.mock.calls.map(([e]) => [e.type, e.data])).toEqual([["waves.snapshot", '{"waves":[2]}']]);
  });

  it("a late log subscriber gets the opened signal and the connection's lines so far", () => {
    const first = renderHook(() => useTaskLog("t-shared"));
    const es = FakeEventSource.instances[0];
    act(() => {
      es._emitOpen();
      es._emitMessage({ data: "tail 1" });
      es._emitMessage({ data: "tail 2" });
    });
    const second = renderHook(() => useTaskLog("t-shared"));
    expect(FakeEventSource.constructorCalls).toHaveLength(1);
    expect(second.result.current.lines).toEqual(["tail 1", "tail 2"]);
    expect(second.result.current.state).toBe("connected");
    act(() => es._emitMessage({ data: "live 3" }));
    expect(first.result.current.lines).toEqual(["tail 1", "tail 2", "live 3"]);
    expect(second.result.current.lines).toEqual(["tail 1", "tail 2", "live 3"]);
  });

  it("restarts every subscriber's log buffer with the tail a reconnected stream re-sends", () => {
    const first = renderHook(() => useTaskLog("t-reconnect"));
    const second = renderHook(() => useTaskLog("t-reconnect"));
    const es = FakeEventSource.instances[0];
    act(() => {
      es._emitOpen();
      es._emitMessage({ data: "line 1" });
      es._emitError();
    });
    expect(second.result.current.state).toBe("reconnecting");
    act(() => vi.advanceTimersByTime(1000));
    expect(FakeEventSource.constructorCalls).toHaveLength(2);
    const next = FakeEventSource.instances[1];
    act(() => {
      next._emitOpen();
      next._emitMessage({ data: "line 1" });
      next._emitMessage({ data: "line 2" });
    });
    expect(first.result.current.lines).toEqual(["line 1", "line 2"]);
    expect(second.result.current.lines).toEqual(["line 1", "line 2"]);
    expect(live()).toHaveLength(1);
  });

  it("a terminal frame ends the stream for every subscriber; any one reconnect reopens it for all", () => {
    const first = renderHook(() => useTaskLog("t-gone"));
    const es = FakeEventSource.instances[0];
    act(() => {
      es._emitOpen();
      es._emitMessage({ data: "last words" });
      es._emitNamed("pod-gone", { data: "{}" });
    });
    const late = renderHook(() => useTaskLog("t-gone"));
    expect(late.result.current.state).toBe("pod-gone");
    expect(late.result.current.lines).toEqual(["last words"]);
    expect(FakeEventSource.constructorCalls).toHaveLength(1);

    act(() => late.result.current.reconnect());
    expect(FakeEventSource.constructorCalls).toHaveLength(2);
    expect(first.result.current.state).toBe("connecting");
    expect(late.result.current.state).toBe("connecting");
  });

  it(`holds at most MAX_SSE_CONNECTIONS (${MAX_SSE_CONNECTIONS}) distinct streams open; the next waits for a free one`, () => {
    const hooks = Array.from({ length: MAX_SSE_CONNECTIONS + 1 }, (_, i) =>
      renderHook(() => useSSEStream(`/stream/${i}`)),
    );
    expect(FakeEventSource.constructorCalls.map((c) => c.url)).toEqual(
      Array.from({ length: MAX_SSE_CONNECTIONS }, (_, i) => `/stream/${i}`),
    );
    expect(openSSEConnectionCount()).toBe(MAX_SSE_CONNECTIONS);
    expect(hooks[MAX_SSE_CONNECTIONS].result.current.state).toBe("connecting");

    hooks[0].unmount();
    expect(FakeEventSource.constructorCalls.at(-1)!.url).toBe(`/stream/${MAX_SSE_CONNECTIONS}`);
    expect(live()).toHaveLength(MAX_SSE_CONNECTIONS);
    for (const hook of hooks.slice(1)) hook.unmount();
    expect(live()).toHaveLength(0);
  });
});
