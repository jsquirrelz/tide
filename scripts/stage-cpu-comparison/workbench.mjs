// A private Chrome debugging endpoint and the dashboard port-forward both
// stay on loopback. Only counts and timings leave the browser, never log text.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { setTimeout as delay } from "node:timers/promises";

const { fields, dashboardPort, debugPort } = JSON.parse(readFileSync(0, "utf8"));
for (const port of [dashboardPort, debugPort]) assert(Number.isInteger(port) && port > 0 && port <= 65535);
const origin = "http://127.0.0.1:" + dashboardPort;
const debug = "http://127.0.0.1:" + debugPort;
const version = await (await fetch(debug + "/json/version", { redirect: "error", signal: AbortSignal.timeout(3000) })).json();
assert.equal(new URL(version.webSocketDebuggerUrl).origin, debug.replace("http:", "ws:"));
const ws = new WebSocket(version.webSocketDebuggerUrl);
await new Promise((resolve, reject) => { ws.onopen = resolve; ws.onerror = reject; });
const pending = new Map();
const httpErrors = [];
const path = "/api/v1/projects/" + encodeURIComponent(fields.project) + "/";
let next = 0, sessionId, stream, frames = 0, exceptions = 0, mutations = 0;
ws.onmessage = ({ data }) => {
  const { id, method, params, result, error, sessionId: received } = JSON.parse(data);
  if (id) {
    const p = pending.get(id);
    if (!p) return;
    pending.delete(id);
    clearTimeout(p.timer);
    if (error) p.reject(Error("Chrome command failed"));
    else p.resolve(result);
    return;
  }
  if (!sessionId || received !== sessionId) return;
  if (method === "Runtime.exceptionThrown") exceptions++;
  if (method === "Network.requestWillBeSent" && params.request.method !== "GET") mutations++;
  if (method === "Network.responseReceived") {
    const url = new URL(params.response.url);
    if (url.origin !== origin) return;
    if (params.response.status >= 400 && httpErrors.length < 32) httpErrors.push(params.response.status);
    if (url.pathname !== path + "dispatch-log" || params.response.status !== 200) return;
    const keys = ["namespace", "projectUid", "job", "jobUid", "pod", "podUid", "container"];
    if (keys.every(k => url.searchParams.getAll(k).length === 1 && url.searchParams.get(k) === fields[k])) {
      stream = params.requestId;
      frames = 0;
    }
  }
  if (method === "Network.eventSourceMessageReceived" && params.requestId === stream && params.eventName === "message") frames++;
};
function call(method, params = {}, scope = sessionId) {
  return new Promise((resolve, reject) => {
    const id = ++next;
    const timer = setTimeout(() => { pending.delete(id); reject(Error("Chrome timeout")); }, 4000);
    pending.set(id, { resolve, reject, timer });
    ws.send(JSON.stringify({ id, method, params, sessionId: scope || undefined }));
  });
}

const { browserContextId } = await call("Target.createBrowserContext", { disposeOnDetach: true });
try {
  const { targetId } = await call("Target.createTarget", { url: "about:blank", browserContextId });
  ({ sessionId } = await call("Target.attachToTarget", { targetId, flatten: true }));
  for (const domain of ["Page", "Runtime", "Network"]) await call(domain + ".enable");
  const url = origin + "/workbench?" + new URLSearchParams(fields);
  await call("Page.navigate", { url });
  const observe = () => {
    const q = new URLSearchParams(location.search);
    const console = document.querySelector(".tide-log-console");
    const pane = console?.querySelector("pre");
    const state = console?.querySelector('[aria-label="Log stream state"]')?.textContent;
    if (!pane || !state || !["projectUid", "jobUid", "podUid"].every(k => q.get(k) && state.includes(q.get(k)))) return;
    if (pane.getAttribute("aria-label") !== "Logs from " + q.get("pod") + "/" + q.get("container")) return;
    const lines = pane.textContent.split("\n");
    const last = Date.parse(lines.at(-1).split(" ")[0]);
    if (!Number.isFinite(last) || !state.includes("· connected")) return;
    return { time: Date.now() / 1000, lines: lines.length, last: last / 1000,
      width: innerWidth, scrollWidth: document.documentElement.scrollWidth };
  };
  const deadline = Date.now() + 23000;
  let first, last, selected;
  do {
    await delay(250);
    const { result } = await call("Runtime.evaluate", { expression: '(' + observe.toString() + ')()', returnByValue: true });
    if (!stream || !frames || !result.value) continue;
    const sample = { ...result.value, frames };
    if (stream !== selected) {
      selected = stream;
      first = sample;
    } else if (sample.frames > first.frames && sample.lines > first.lines && sample.last > first.last && sample.last >= first.time) {
      last = sample;
      break;
    }
  } while (Date.now() < deadline);
  process.stdout.write(JSON.stringify({ first, last, httpErrors, mutations, exceptions }));
} finally {
  try { await call("Target.disposeBrowserContext", { browserContextId }, null); }
  finally { ws.close(); }
}
