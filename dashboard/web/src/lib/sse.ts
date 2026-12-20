/*
 * sse.ts (plan 04-16)
 *
 *   Two browser-side hooks that consume the dashboard backend's SSE
 *   surface (cmd/dashboard/api/events_sse.go + cmd/dashboard/api/logs_sse.go,
 *   shipped in plan 04-11).
 *
 *   useSSEStream(url): generic project-events stream. Tracks connection
 *     state, accumulates raw `MessageEvent`s, exposes `lastEventId` for
 *     UI/debugging. Pitfall 22 client-side mitigation: useEffect cleanup
 *     closes the EventSource on unmount. Browser-native EventSource
 *     handles Last-Event-ID header round-tripping per the WHATWG SSE
 *     spec — we simply re-instantiate `new EventSource(url)` on
 *     reconnect.
 *
 *   useTaskLog(taskName, namespace?): per-task pod-log stream. Built on
 *     useSSEStream. Maintains a 5000-line ring buffer (UI-SPEC §8
 *     "ring-buffer-capped at 5000 lines" — bounds browser memory so a
 *     runaway log stream cannot DoS the tab; T-04-D-eventsource-leak
 *     mitigation). Subscribes to the URL shape
 *     `/api/v1/tasks/{name}/log[?namespace=foo]` — the namespace query
 *     param (DASH-04) routes the backend to the right pod; omitted, the
 *     backend defaults to "default" (cmd/dashboard/api/logs_sse.go).
 *
 *   Reconnect strategy: exponential backoff capped at 30s, schedules a
 *   re-instantiation through window.setTimeout so the test's fake
 *   timers can drive it. Browser-native Last-Event-ID is sent on the
 *   reconnect request automatically.
 */
import { useCallback, useEffect, useReducer, useRef, useState } from "react";

export type SSEState =
  | "connecting"
  | "connected"
  | "reconnecting"
  | "offline";

export type SSEStreamResult = {
  /**
   * Latest accumulator of MessageEvents received since mount. Capped at
   * MAX_SSE_EVENTS (oldest dropped on overflow) so a long-lived stream
   * cannot leak unbounded MessageEvent references (CR-05 fix — each
   * MessageEvent holds DOM-side references; uncapped growth on a
   * project-event stream produced a hundreds-of-MB leak on workday-open
   * dashboard tabs).
   */
  events: MessageEvent[];
  /** Connection state — drives the header pill + log-streamer chrome. */
  state: SSEState;
  /** Highest numeric event id observed; 0 if none. */
  lastEventId: number;
  /**
   * Monotonic total of events received since mount (CR-05 fix). Consumers
   * use this — not `events.length` — to detect new events when the buffer
   * has been sliced. Resets to 0 on remount (url change).
   */
  totalReceived: number;
  /**
   * DASH-04: the last named terminal SSE frame observed on this stream
   * (`pod-gone` / `error` / `idle-timeout`), or null if none. Only populated
   * when the consumer opts in via `terminalEventTypes`. When set, the stream
   * has been closed deliberately by the server and the auto-reconnect loop is
   * suppressed — consumers reopen explicitly via `reconnect()`.
   */
  terminalEvent: string | null;
  /**
   * Manually reopen the stream after a terminal frame or transport error:
   * clears the terminal flag, resets exponential backoff, and constructs a
   * fresh EventSource. Wired to the D-14 Reconnect button. No-op after
   * unmount.
   */
  reconnect: () => void;
};

const MAX_BACKOFF_MS = 30_000;
const INITIAL_BACKOFF_MS = 1_000;
const MAX_RING_LINES = 5_000;
/**
 * CR-05 fix: hard cap on retained MessageEvent references inside the
 * stream-level buffer. Chosen at 1000 because most UI consumers
 * (useTaskLog ring buffer at 5000 lines) cap their own derived state
 * downstream — the stream buffer is a short-lived hand-off, not a log
 * store. Combined with totalReceived consumers can detect slice drops
 * and re-sync.
 */
export const MAX_SSE_EVENTS = 1_000;

/**
 * Named SSE event types the dashboard backend emits on the project-events
 * stream (cmd/dashboard/api/events_sse.go). The backend names every event
 * `<kind>.<action>` — e.g. `project.create`, `plan.update`, `task.delete` —
 * so the browser-native EventSource `onmessage` handler (which fires ONLY for
 * unnamed `event: message` frames) never sees them. useSSEStream registers its
 * handler for every name in this list via addEventListener so consumers
 * actually receive data and the panes live-update.
 */
export const SSE_PROJECT_EVENT_TYPES: string[] = (
  ["project", "milestone", "phase", "plan", "task", "wave"] as const
).flatMap((kind) =>
  (["create", "update", "delete"] as const).map(
    (action) => `${kind}.${action}`,
  ),
// UI-SPEC C3 (15-07-PLAN.md): waves.snapshot is a named event outside the
// <kind>.<action> generator matrix — plural "waves" keeps it distinct from
// the Wave-CRD wave.create/update/delete events. Named events NOT in this list
// never reach onMessage — registering here is build-blocking if missed.
).concat(["waves.snapshot"]);

/**
 * DASH-04: named terminal SSE frames the task-log backend
 * (cmd/dashboard/api/logs_sse.go) emits before it closes the stream. Each is
 * a deliberate server-side close — NOT a transient transport hiccup — so the
 * hook must STOP its exponential-backoff reconnect on any of these (blindly
 * reconnecting against a garbage-collected pod is the DASH-04 infinite-loop
 * bug). Only the log stream opts in (via `terminalEventTypes`); the
 * project-events stream never registers these names, so its auto-reconnect
 * behavior is untouched.
 */
export const SSE_LOG_TERMINAL_EVENT_TYPES = [
  "pod-gone",
  "error",
  "idle-timeout",
] as const;

export type SSEStreamOptions = {
  /** Callback consumers with their own bounded buffer can avoid duplicate retention. */
  retainEvents?: boolean;
  /**
   * CR-05 fix: per-event callback fired synchronously for EVERY incoming
   * MessageEvent (not subject to the stream-buffer cap). Consumers that
   * derive their own state (e.g. useTaskLog's 5000-line ring buffer) MUST
   * use this rather than reading `events` so they don't lose events when
   * the stream buffer slices on overflow. The callback runs inside
   * EventSource.onmessage; keep it cheap.
   */
  onMessage?: (e: MessageEvent) => void;
  /**
   * DASH-04 opt-in: named terminal SSE event types (see
   * SSE_LOG_TERMINAL_EVENT_TYPES). When provided, the hook binds a listener
   * for each name; receiving one records it in `terminalEvent`, closes the
   * socket exactly once, and permanently suppresses the auto-reconnect loop.
   * Consumers that leave this undefined keep the unchanged automatic-backoff
   * behavior.
   */
  terminalEventTypes?: readonly string[];
  /**
   * DASH-04: ref-held callback fired when a terminal frame arrives, carrying
   * the event type (`pod-gone` / `error` / `idle-timeout`). Mirrors the
   * onMessage ref idiom so callback-identity changes never reopen the stream.
   */
  onTerminal?: (type: string, e: MessageEvent) => void;
  /**
   * Ref-held callback fired synchronously when a connection opens, before any
   * of its messages. A server that re-sends its tail on every new stream lets
   * the consumer restart its buffer here.
   */
  onOpen?: () => void;
  /**
   * The server re-sends a tail on every new connection (the log streams). A
   * subscriber that attaches to an already-open shared stream then receives
   * onOpen followed by the connection's messages so far, bounded at
   * MAX_SSE_EVENTS, as its own connection would have delivered them.
   */
  replayConnection?: boolean;
};

/**
 * Same-origin connection budget. Chrome allows six concurrent HTTP/1.1
 * connections per origin; an EventSource holds one for its whole life, so
 * six open streams stall every further same-origin navigation and fetch.
 * Every SSE consumer in the SPA goes through the shared streams below:
 *
 *   - one EventSource per distinct stream URL, however many components
 *     follow it (the legacy page's planning graph, plan view, task detail and
 *     running-waves pane all share `/api/v1/projects/{name}/events`);
 *   - at most MAX_SSE_CONNECTIONS distinct streams hold a connection at once.
 *     A further distinct stream waits in "connecting" until one closes (first
 *     come, first served), leaving the rest of the per-origin pool to fetches
 *     and navigations.
 *
 *   Per page this means: the legacy page opens at most two (its project-events
 *   stream and the open task's log); the workbench opens one dispatch-log
 *   stream per distinct bound Pod container across its log panes, never more
 *   than MAX_SSE_CONNECTIONS.
 */
export const MAX_SSE_CONNECTIONS = 4;

/**
 * Named frames that replace the consumer's whole state. The project-events
 * server writes waves.snapshot once on every subscribe, so a subscriber that
 * attaches to an already-open stream receives the latest one on attach.
 */
export const SSE_SNAPSHOT_EVENT_TYPES: readonly string[] = ["waves.snapshot"];

type StreamStatus = { state: SSEState; terminalEvent: string | null };

type StreamSubscriber = {
  onMessage: (e: MessageEvent) => void;
  onOpen: () => void;
  onTerminal: (type: string, e: MessageEvent) => void;
  onStatus: (status: StreamStatus) => void;
  terminalTypes?: readonly string[];
  replayConnection: boolean;
};

type SharedStream = {
  url: string;
  subscribers: Set<StreamSubscriber>;
  es: EventSource | null;
  /** Holds one of the MAX_SSE_CONNECTIONS slots. */
  slot: boolean;
  status: StreamStatus;
  terminalMessage: MessageEvent | null;
  /** The current connection has opened; late subscribers get onOpen. */
  opened: boolean;
  attempt: number;
  timer: ReturnType<typeof setTimeout> | null;
  /** Messages since the current connection opened, kept once a subscriber asks for them. */
  retainHistory: boolean;
  history: MessageEvent[];
  snapshots: Map<string, MessageEvent>;
  boundTerminalTypes: Set<string>;
};

const streams = new Map<string, SharedStream>();
const waitingForSlot: SharedStream[] = [];

/** Streams currently holding a connection (or about to reopen one). Diagnostics and tests. */
export function openSSEConnectionCount(): number {
  let n = 0;
  for (const s of streams.values()) if (s.es) n += 1;
  return n;
}

function eachSubscriber(stream: SharedStream, fn: (sub: StreamSubscriber) => void) {
  for (const sub of [...stream.subscribers]) {
    try {
      fn(sub);
    } catch {
      /* consumer-thrown errors must not poison the stream */
    }
  }
}

function setStatus(stream: SharedStream, status: StreamStatus) {
  stream.status = status;
  eachSubscriber(stream, (sub) => sub.onStatus(status));
}

function closeSocket(stream: SharedStream) {
  if (!stream.es) return;
  try {
    stream.es.close();
  } catch {
    /* ignore */
  }
  stream.es = null;
}

function acquireSlot(stream: SharedStream) {
  let held = 0;
  for (const s of streams.values()) if (s.slot) held += 1;
  if (held < MAX_SSE_CONNECTIONS) {
    stream.slot = true;
    openStream(stream);
  } else if (!waitingForSlot.includes(stream)) {
    waitingForSlot.push(stream);
  }
}

function releaseSlot(stream: SharedStream) {
  if (!stream.slot) return;
  stream.slot = false;
  const next = waitingForSlot.shift();
  if (next) {
    next.slot = true;
    openStream(next);
  }
}

function isTerminalFor(stream: SharedStream, type: string): boolean {
  for (const sub of stream.subscribers) {
    if (sub.terminalTypes?.includes(type)) return true;
  }
  return false;
}

function bindTerminalTypes(stream: SharedStream, types: readonly string[] | undefined) {
  const es = stream.es;
  if (!es || !types) return;
  for (const type of types) {
    if (stream.boundTerminalTypes.has(type)) continue;
    stream.boundTerminalTypes.add(type);
    // DASH-04: named terminal frames (opt-in, log streams only). Receiving
    // one closes the socket exactly once and suppresses auto-reconnect —
    // the server has deliberately ended the stream.
    es.addEventListener(type, ((e: MessageEvent) => {
      if (stream.es !== es) return;
      // A real browser also routes transport-level errors to
      // addEventListener("error") — but those are plain Events, not
      // MessageEvents. Only a genuine `event: <name>` SSE frame carries
      // data; ignore anything else so a network blip isn't misread as a
      // permanent stream-error (that path stays owned by onerror below).
      if (!(e instanceof MessageEvent)) return;
      if (!isTerminalFor(stream, e.type)) return;
      // Break the auto-reconnect loop: cancel any pending timer and close
      // this socket exactly once. Do NOT reopen (DASH-04 infinite-loop
      // fix). Manual reopen goes through reconnect().
      if (stream.timer) {
        clearTimeout(stream.timer);
        stream.timer = null;
      }
      closeSocket(stream);
      releaseSlot(stream);
      stream.terminalMessage = e;
      setStatus(stream, { state: "offline", terminalEvent: e.type });
      eachSubscriber(stream, (sub) => {
        if (sub.terminalTypes?.includes(e.type)) sub.onTerminal(e.type, e);
      });
    }) as EventListener);
  }
}

function openStream(stream: SharedStream) {
  if (!stream.subscribers.size) return;
  const es = new EventSource(stream.url);
  stream.es = es;
  stream.opened = false;
  stream.boundTerminalTypes = new Set();
  // close() cannot retract callbacks already queued by the browser, and a
  // manual reconnect can replace the socket while subscribers stay.
  const current = () => stream.es === es;

  es.onopen = () => {
    if (!current()) return;
    stream.attempt = 0;
    stream.opened = true;
    stream.history = [];
    eachSubscriber(stream, (sub) => sub.onOpen());
    setStatus(stream, { state: "connected", terminalEvent: null });
  };

  // Shared message handler. The backend names every project event
  // (`project.create`, `plan.update`, …), so binding `onmessage` alone
  // would never fire — `onmessage` only catches unnamed `event: message`
  // frames. We register this same handler for every named event below.
  const handler = (e: MessageEvent) => {
    if (!current()) return;
    if (SSE_SNAPSHOT_EVENT_TYPES.includes(e.type)) stream.snapshots.set(e.type, e);
    if (stream.retainHistory) {
      stream.history.push(e);
      if (stream.history.length > MAX_SSE_EVENTS) stream.history.shift();
    }
    if (stream.status.state !== "connected") stream.status = { ...stream.status, state: "connected" };
    eachSubscriber(stream, (sub) => sub.onMessage(e));
  };
  // Harmless fallback for unnamed frames (e.g. the log stream, which
  // emits plain `event: message`). Listeners are discarded together with
  // the EventSource instance on close().
  es.onmessage = handler;
  for (const type of SSE_PROJECT_EVENT_TYPES) {
    es.addEventListener(type, handler as EventListener);
  }
  for (const sub of stream.subscribers) bindTerminalTypes(stream, sub.terminalTypes);

  es.onerror = () => {
    if (!current()) return;
    // Close the dead socket exactly once — owning the close ourselves is
    // required to break the browser's built-in auto-retry (the browser
    // would otherwise reconnect on its own timer, racing our
    // exponential-backoff schedule).
    closeSocket(stream);
    // DASH-04: if a terminal frame already fired, the server closed the
    // stream on purpose — the transport error is just that close landing.
    if (stream.status.terminalEvent) return;
    setStatus(stream, { state: "reconnecting", terminalEvent: null });
    const backoff = Math.min(INITIAL_BACKOFF_MS * Math.pow(2, stream.attempt), MAX_BACKOFF_MS);
    stream.attempt += 1;
    stream.timer = setTimeout(() => {
      stream.timer = null;
      openStream(stream);
    }, backoff);
  };
}

/**
 * DASH-04: manual reopen after a terminal frame or transport error, shared by
 * every subscriber of the stream. Clears the terminal flag + backoff, tears
 * down any live socket / pending timer, and constructs a fresh EventSource.
 */
function reconnectStream(stream: SharedStream) {
  if (stream.timer) {
    clearTimeout(stream.timer);
    stream.timer = null;
  }
  closeSocket(stream);
  stream.attempt = 0;
  stream.terminalMessage = null;
  setStatus(stream, { state: "connecting", terminalEvent: null });
  if (stream.slot) openStream(stream);
  else acquireSlot(stream);
}

function subscribeStream(url: string, sub: StreamSubscriber) {
  let stream = streams.get(url);
  const created = !stream;
  if (!stream) {
    stream = {
      url,
      subscribers: new Set(),
      es: null,
      slot: false,
      status: { state: "connecting", terminalEvent: null },
      terminalMessage: null,
      opened: false,
      attempt: 0,
      timer: null,
      retainHistory: false,
      history: [],
      snapshots: new Map(),
      boundTerminalTypes: new Set(),
    };
    streams.set(url, stream);
  }
  const s = stream;
  // A subscriber joining an open stream gets what its own new connection
  // would have delivered first: the opened signal, then the connection's
  // messages so far (log tails) or the latest snapshot frames.
  const replay = s.retainHistory && sub.replayConnection ? [...s.history] : [...s.snapshots.values()];
  if (sub.replayConnection) s.retainHistory = true;
  s.subscribers.add(sub);
  sub.onStatus(s.status);
  if (created) {
    acquireSlot(s);
  } else {
    bindTerminalTypes(s, sub.terminalTypes);
    if (s.opened) {
      try {
        sub.onOpen();
        for (const e of replay) sub.onMessage(e);
        const t = s.terminalMessage;
        if (t && sub.terminalTypes?.includes(t.type)) sub.onTerminal(t.type, t);
      } catch {
        /* consumer-thrown errors must not poison the stream */
      }
    }
  }
  return {
    reconnect: () => {
      if (s.subscribers.has(sub)) reconnectStream(s);
    },
    unsubscribe: () => {
      if (!s.subscribers.delete(sub) || s.subscribers.size) return;
      // Pitfall 22 (client side) — the last subscriber closes the socket.
      if (s.timer) {
        clearTimeout(s.timer);
        s.timer = null;
      }
      closeSocket(s);
      streams.delete(s.url);
      const waiting = waitingForSlot.indexOf(s);
      if (waiting >= 0) waitingForSlot.splice(waiting, 1);
      releaseSlot(s);
    },
  };
}

/**
 * useSSEStream subscribes to the given SSE URL through the SPA's shared
 * stream for that URL. Returns the running accumulator + connection state +
 * highest event id observed, all counted from this subscriber's attach.
 *
 * Cleanup contract: unmount detaches this subscriber; the last subscriber of a
 * URL closes its EventSource exactly once (Pitfall 22 client-side). Reconnect
 * and backoff belong to the shared stream, so every subscriber of a URL sees
 * the same connection state.
 */
export function useSSEStream(
  url: string,
  options?: SSEStreamOptions,
): SSEStreamResult {
  const [, forceRender] = useReducer((x: number) => x + 1, 0);
  const resultRef = useRef<SSEStreamResult>({
    events: [],
    state: "connecting",
    lastEventId: 0,
    totalReceived: 0,
    terminalEvent: null,
    reconnect: () => {},
  });
  // Latest callbacks — held in refs so identity changes never re-open or
  // re-subscribe the stream.
  const onMessageRef = useRef<SSEStreamOptions["onMessage"]>(options?.onMessage);
  onMessageRef.current = options?.onMessage;
  const onTerminalRef = useRef<SSEStreamOptions["onTerminal"]>(options?.onTerminal);
  onTerminalRef.current = options?.onTerminal;
  const onOpenRef = useRef<SSEStreamOptions["onOpen"]>(options?.onOpen);
  onOpenRef.current = options?.onOpen;
  const retainEventsRef = useRef(options?.retainEvents !== false);
  retainEventsRef.current = options?.retainEvents !== false;
  const terminalTypesRef = useRef<readonly string[] | undefined>(
    options?.terminalEventTypes,
  );
  terminalTypesRef.current = options?.terminalEventTypes;
  const replayConnectionRef = useRef(options?.replayConnection === true);
  replayConnectionRef.current = options?.replayConnection === true;
  // Populated by the effect so the returned reconnect() can reopen the
  // stream from outside the effect closure.
  const reconnectRef = useRef<() => void>(() => {});

  useEffect(() => {
    // Empty url = disabled stream (e.g. PlanningDAGView with no project
    // selected). Skip subscription so tests and the no-project state don't
    // spawn EventSources or trip the reconnect-backoff loop.
    if (!url) return;
    let attached = true;
    const subscription = subscribeStream(url, {
      replayConnection: replayConnectionRef.current,
      terminalTypes: terminalTypesRef.current,
      onStatus: (status) => {
        if (!attached) return;
        resultRef.current = { ...resultRef.current, ...status };
        forceRender();
      },
      onOpen: () => {
        if (attached) onOpenRef.current?.();
      },
      onTerminal: (type, e) => {
        if (attached) onTerminalRef.current?.(type, e);
      },
      onMessage: (e) => {
        if (!attached) return;
        // CR-05 fix: invoke the per-event callback FIRST (before any buffer
        // mutation) so derived consumers like useTaskLog observe every
        // event independent of the stream-buffer cap.
        if (onMessageRef.current) {
          try {
            onMessageRef.current(e);
          } catch {
            /* consumer-thrown errors must not poison the stream */
          }
        }
        // CR-05 fix: cap the retained events array at MAX_SSE_EVENTS.
        // Slice from the end on overflow (keep the newest) so consumers
        // see continuous tail behavior. Track totalReceived monotonically
        // so derived consumers can distinguish "new events" from "events
        // I already saw at the same index" when slicing shifts indices.
        const appended = retainEventsRef.current ? resultRef.current.events.concat(e) : [];
        const nextEvents =
          appended.length > MAX_SSE_EVENTS
            ? appended.slice(appended.length - MAX_SSE_EVENTS)
            : appended;
        const eid = parseInt(e.lastEventId ?? "", 10);
        const nextLast = Number.isFinite(eid)
          ? Math.max(resultRef.current.lastEventId, eid)
          : resultRef.current.lastEventId;
        resultRef.current = {
          ...resultRef.current,
          events: nextEvents,
          state: "connected",
          lastEventId: nextLast,
          totalReceived: resultRef.current.totalReceived + 1,
        };
        forceRender();
      },
    });
    reconnectRef.current = subscription.reconnect;

    return () => {
      attached = false;
      subscription.unsubscribe();
      resultRef.current = { ...resultRef.current, state: "offline" };
      reconnectRef.current = () => {};
    };
    // We intentionally re-subscribe only when URL changes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [url]);

  const reconnect = useCallback(() => {
    reconnectRef.current();
  }, []);

  return { ...resultRef.current, reconnect };
}

export type TaskLogState =
  | SSEState
  | "idle-closed"
  | "pod-gone"
  | "stream-error";

export type TaskLogResult = {
  lines: string[];
  state: TaskLogState;
  /**
   * Manually reopen the log stream after a terminal frame — clears the
   * terminal state, resets backoff, and constructs a fresh EventSource.
   * Wired to the D-14 stream-error Reconnect button.
   */
  reconnect: () => void;
};

/**
 * DASH-04: maps each named terminal SSE frame to the TaskLogState the log
 * drawer renders. `pod-gone` is honest-and-final (message only, D-13);
 * `error` is recoverable (manual Reconnect, D-14); `idle-timeout` reuses the
 * existing idle-closed copy.
 */
const TERMINAL_STATE_BY_EVENT: Record<string, TaskLogState> = {
  "pod-gone": "pod-gone",
  error: "stream-error",
  "idle-timeout": "idle-closed",
};

/**
 * useTaskLog subscribes to the per-task pod-log SSE stream
 * (`/api/v1/tasks/{name}/log[?namespace=foo]`). Wraps useSSEStream and
 * transforms each incoming `MessageEvent.data` into a single text line.
 * Ring-buffer caps at 5000 lines (oldest dropped) so a runaway log cannot
 * exhaust the tab's heap.
 *
 * DASH-04: `namespace` threads the selected project's namespace into the
 * log URL so a pod outside "default" resolves. Mirrors api.ts's
 * withNamespace idiom; omitting it keeps the back-compat default-namespace
 * URL shape.
 */
export function useTaskLog(taskName: string, namespace?: string): TaskLogResult {
  const base = `/api/v1/tasks/${encodeURIComponent(taskName)}/log`;
  const url = namespace
    ? `${base}?namespace=${encodeURIComponent(namespace)}`
    : base;

  // CR-05 fix: derive lines from a per-event callback instead of polling
  // stream.events. The stream-level buffer is capped at MAX_SSE_EVENTS, so
  // reading events.length-based offsets would miss messages on overflow.
  // The callback fires for every event independent of the stream buffer.
  //
  // setLines uses the functional updater so React 18's automatic batching
  // can coalesce N synchronous emissions into one render commit; each call
  // updates `prev` in the closure so no events are lost across the
  // synchronous burst.
  const [lines, setLines] = useState<string[]>([]);

  // Reset the buffer whenever the stream url changes — either the task name
  // OR the namespace (DASH-04) shifts the target pod, so stale lines from the
  // prior pod must not bleed through. Declared before the subscription so a
  // shared stream's replay on attach lands after the reset, not before it.
  useEffect(() => {
    setLines([]);
  }, [url]);

  const stream = useSSEStream(url, {
    // logs_sse re-sends its tail on every new stream: each connection
    // restarts the buffer, and a pane attaching to an open stream gets that
    // connection's lines replayed.
    replayConnection: true,
    onOpen: () => setLines([]),
    onMessage: (e: MessageEvent) => {
      const data = String(e.data);
      setLines((prev) => {
        const next = prev.length >= MAX_RING_LINES
          ? // Already at cap: drop the oldest, append the new line.
            // slice(1) is O(n) but n is bounded at MAX_RING_LINES (5000),
            // and the per-event work stays O(MAX_RING_LINES) total.
            [...prev.slice(1), data]
          : [...prev, data];
        return next;
      });
    },
    terminalEventTypes: SSE_LOG_TERMINAL_EVENT_TYPES,
  });

  const streamReconnect = stream.reconnect;
  const reconnect = useCallback(() => {
    setLines([]);
    streamReconnect();
  }, [streamReconnect]);

  // DASH-04: a terminal frame (pod-gone/error/idle-timeout) is
  // authoritative: the server closed the stream deliberately, so surface it
  // over the raw transport state as an explicit, honest placeholder rather
  // than a silently-empty viewport. It belongs to the shared stream, so a
  // reconnect from any pane following this log clears it everywhere.
  const terminalState: TaskLogState | null = stream.terminalEvent
    ? TERMINAL_STATE_BY_EVENT[stream.terminalEvent] ?? "stream-error"
    : null;
  const state: TaskLogState = terminalState ?? stream.state;
  return { lines, state, reconnect };
}
