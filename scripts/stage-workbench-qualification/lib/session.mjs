// Drives one disposable Chrome browser context over the DevTools protocol.
// The debugging endpoint and the dashboard port-forward both stay on loopback.
import assert from "node:assert/strict";
import fs from "node:fs/promises";
import path from "node:path";
import { setTimeout as delay } from "node:timers/promises";
import { createRecorder, isMutatingMethod, missingObservations, openEventStreams, parseArgs, VIEWPORTS } from "./checks.mjs";
import { startProxy } from "./proxy.mjs";

export { delay };

async function openSession({ origin, debugPort }) {
  const debug = "http://127.0.0.1:" + debugPort;
  const version = await (await fetch(debug + "/json/version", { redirect: "error", signal: AbortSignal.timeout(3000) })).json();
  assert.equal(new URL(version.webSocketDebuggerUrl).origin, debug.replace("http:", "ws:"));
  const ws = new WebSocket(version.webSocketDebuggerUrl);
  await new Promise((resolve, reject) => { ws.onopen = resolve; ws.onerror = reject; });

  const pending = new Map();
  const listeners = new Set();
  let next = 0, sessionId;
  let phase = "setup";
  // Cross-document navigations of the main frame; each request records the
  // document that issued it, so streams of an unloaded page never count.
  let doc = 0;
  const phases = new Map([["setup", { allowStatuses: [] }]]);
  const requests = new Map();
  const mutations = [], httpErrors = [], exceptions = [];

  ws.onmessage = ({ data }) => {
    const { id, method, params, result, error, sessionId: received } = JSON.parse(data);
    if (id) {
      const p = pending.get(id);
      if (!p) return;
      pending.delete(id);
      clearTimeout(p.timer);
      if (error) p.reject(new Error(`Chrome ${p.method} failed: ${error.message}`));
      else p.resolve(result);
      return;
    }
    if (!sessionId || received !== sessionId) return;
    if (method === "Page.frameNavigated" && !params.frame.parentId) doc += 1;
    if (method === "Runtime.exceptionThrown") exceptions.push({ phase, text: params.exceptionDetails?.exception?.className ?? params.exceptionDetails?.text ?? "exception" });
    if (method === "Network.requestWillBeSent") {
      const { requestId, request, type } = params;
      requests.set(requestId, { requestId, method: request.method, url: request.url, type, phase, doc, status: null, finished: false, failed: null, messages: [] });
      if (isMutatingMethod(request.method)) mutations.push({ phase, method: request.method, url: redact(request.url) });
    }
    if (method === "Network.responseReceived") {
      const r = requests.get(params.requestId);
      if (r) r.status = params.response.status;
      if (new URL(params.response.url).origin === origin && params.response.status >= 400) httpErrors.push({ phase: r?.phase ?? phase, status: params.response.status, path: new URL(params.response.url).pathname });
    }
    if (method === "Network.loadingFinished") { const r = requests.get(params.requestId); if (r) r.finished = true; }
    if (method === "Network.loadingFailed") { const r = requests.get(params.requestId); if (r) r.failed = params.canceled ? "canceled" : params.errorText; }
    if (method === "Network.eventSourceMessageReceived") requests.get(params.requestId)?.messages.push({ event: params.eventName, data: params.data });
    for (const listener of listeners) listener(method, params);
  };

  function call(method, params = {}, scope = sessionId, timeout = 10000) {
    return new Promise((resolve, reject) => {
      const id = ++next;
      const timer = setTimeout(() => { pending.delete(id); reject(new Error(`Chrome ${method} timed out`)); }, timeout);
      pending.set(id, { resolve, reject, timer, method });
      ws.send(JSON.stringify({ id, method, params, sessionId: scope || undefined }));
    });
  }

  const { browserContextId } = await call("Target.createBrowserContext", { disposeOnDetach: true }, null);
  const { targetId } = await call("Target.createTarget", { url: "about:blank", browserContextId }, null);
  ({ sessionId } = await call("Target.attachToTarget", { targetId, flatten: true }, null));
  for (const domain of ["Page", "Runtime", "Network"]) await call(domain + ".enable");

  const session = {
    origin,
    call,
    requests,
    mutations,
    httpErrors,
    exceptions,
    phases,
    on(listener) { listeners.add(listener); return () => listeners.delete(listener); },
    phase(label, { allowStatuses = [] } = {}) { phase = label; phases.set(label, { allowStatuses }); },
    /** Runs a probe from probes.mjs in the page with JSON arguments. */
    async run(fn, ...args) {
      const expression = `(${fn.toString()})(...${JSON.stringify(args)})`;
      const x = await call("Runtime.evaluate", { expression, returnByValue: true, awaitPromise: true });
      if (x.exceptionDetails) throw new Error(`probe ${fn.name} threw: ${x.exceptionDetails.exception?.description?.split("\n")[0] ?? x.exceptionDetails.text}`);
      return x.result.value;
    },
    async navigate(url) {
      await call("Page.navigate", { url });
      await session.waitFor(async () => (await call("Runtime.evaluate", { expression: "document.readyState", returnByValue: true })).result.value === "complete", 15000);
    },
    async reload() {
      await call("Page.reload", {});
      await delay(300);
      await session.waitFor(async () => (await call("Runtime.evaluate", { expression: "document.readyState", returnByValue: true })).result.value === "complete", 15000);
    },
    /** Polls until the predicate returns a truthy value; returns it or undefined. */
    async waitFor(predicate, timeout = 20000, interval = 250) {
      const deadline = Date.now() + timeout;
      do {
        try { const value = await predicate(); if (value) return value; } catch { /* page may be mid-navigation */ }
        await delay(interval);
      } while (Date.now() < deadline);
      return undefined;
    },
    async viewport({ width, height, mobile }) {
      await call("Emulation.setDeviceMetricsOverride", { width, height, deviceScaleFactor: 1, mobile });
      await delay(700);
    },
    /** Same-origin API responses matching a path suffix, oldest first. */
    responses(suffix) {
      return [...requests.values()].filter(r => r.url.startsWith(origin + "/api/") && new URL(r.url).pathname.endsWith(suffix) && r.type !== "EventSource");
    },
    /** The body of the newest finished HTTP 200 response matching the suffix. */
    async latestJSON(suffix, accept = () => true) {
      const done = session.responses(suffix).filter(r => r.status === 200 && r.finished && accept(r));
      for (const r of done.reverse()) {
        try {
          const { body, base64Encoded } = await call("Network.getResponseBody", { requestId: r.requestId });
          return JSON.parse(base64Encoded ? Buffer.from(body, "base64").toString("utf8") : body);
        } catch { /* evicted from the buffer; try an older one */ }
      }
      return undefined;
    },
    /** Paths of the event streams the current document holds open. */
    openStreams() {
      return openEventStreams([...requests.values()], doc);
    },
    streams(match) {
      return [...requests.values()].filter(r => r.type === "EventSource" && match(r.url));
    },
    async close() {
      try { await call("Target.disposeBrowserContext", { browserContextId }, null); } finally { ws.close(); }
    },
  };
  return session;
}

/** Query strings can carry identities, never secrets; paths are enough to audit writes. */
function redact(href) {
  try { const url = new URL(href); return url.origin + url.pathname; } catch { return "unparseable URL"; }
}

/**
 * Shared lifecycle for every procedure: validate inputs, open a fresh browser
 * context, run the body, then record the read-only and error checks per page.
 * With `proxy`, the browser reaches the dashboard through a loopback relay the
 * body can sever (`network.disconnect()`), and `origin` is the relay's.
 */
export async function runProcedure(procedure, body, { proxy = false } = {}) {
  let args, observations;
  try {
    args = parseArgs(process.argv.slice(2));
    observations = JSON.parse(await fs.readFile(args.observations, "utf8"));
  } catch (error) {
    console.error(`usage: node ${procedure}-*.mjs --dashboard-url http://127.0.0.1:<port> --debug-port <port> --observations <file.json> --out <dir>\n${error.message}`);
    process.exit(2);
  }
  const dir = path.join(args.out, procedure);
  await fs.mkdir(dir, { recursive: true });
  const recorder = createRecorder();
  const screenshots = [];
  const missing = missingObservations(observations, procedure);
  let session, network;
  try {
    for (const field of missing) recorder.unobservable(`inputs:${field}`, "the run did not record this observation");
    if (!missing.length && proxy) network = await startProxy(args.origin);
    if (!missing.length) session = await openSession({ ...args, origin: network?.origin ?? args.origin });
    const shot = async name => {
      const { data } = await session.call("Page.captureScreenshot", { format: "png" });
      const file = path.join(dir, name + ".png");
      await fs.writeFile(file, Buffer.from(data, "base64"));
      screenshots.push(file);
    };
    if (session) await body({ session, recorder, observations, shot, origin: session.origin, network, viewports: VIEWPORTS });
  } catch (error) {
    recorder.fail("driver", `${error.name}: ${error.message}`);
    try { const { data } = await session?.call("Page.captureScreenshot", { format: "png" }); if (data) await fs.writeFile(path.join(dir, "failed.png"), Buffer.from(data, "base64")); } catch { /* best effort */ }
  }
  if (session) {
    for (const [label, { allowStatuses }] of session.phases) {
      const writes = session.mutations.filter(m => m.phase === label);
      recorder.check(`read-only:${label}`, { observed: writes, expected: [], pass: writes.length === 0 });
      const unexpected = session.httpErrors.filter(e => e.phase === label && !allowStatuses.includes(e.status));
      recorder.check(`http:${label}`, { observed: session.httpErrors.filter(e => e.phase === label), expected: allowStatuses.length ? `only ${allowStatuses.join("/")}` : "none >= 400", pass: unexpected.length === 0 });
    }
    recorder.check("exceptions", { observed: session.exceptions, expected: [], pass: session.exceptions.length === 0 });
    await session.close().catch(() => {});
  }
  await network?.close();
  const report = {
    procedure: procedure.toUpperCase(),
    verdict: recorder.verdict(),
    ...recorder.counts(),
    startedFrom: { origin: args.origin, ...(network ? { relay: network.origin } : {}), project: observations.project ?? null },
    checks: recorder.results,
    screenshots,
    mutations: session?.mutations ?? [],
    httpErrors: session?.httpErrors ?? [],
    exceptions: session?.exceptions.length ?? null,
  };
  await fs.writeFile(path.join(dir, "report.json"), JSON.stringify(report, null, 2) + "\n");
  console.log(JSON.stringify({
    procedure: report.procedure, verdict: report.verdict, passed: report.passed, failed: report.failed,
    errors: recorder.results.filter(r => r.verdict === "FAIL").map(r => r.id).slice(0, 12),
    httpErrors: report.httpErrors.length, exceptions: report.exceptions, mutations: report.mutations.length,
  }));
  process.exitCode = report.verdict === "PASS" ? 0 : 1;
}
