// Every selector, label and route the drivers rely on must exist in the
// frontend or router source, so a rename fails here before a live run.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { LOG_OVERFLOW_PX, MAX_EVENT_STREAMS, ROLE_LABELS, VIEWPORTS } from "../lib/checks.mjs";
import * as probes from "../lib/probes.mjs";

const repo = new URL("../../../", import.meta.url);
const source = file => readFileSync(new URL(file, repo), "utf8");

test("every relied-on token exists in its source file", () => {
  const missing = probes.SOURCE_CONTRACT.filter(({ file, token }) => !source(file).includes(token));
  assert.deepEqual(missing, []);
});

test("role labels mirror BudgetPane.tsx", () => {
  const pane = source("dashboard/web/src/workbench/BudgetPane.tsx");
  for (const [role, label] of Object.entries(ROLE_LABELS)) assert.ok(pane.includes(`${role}: "${label}"`), role);
});

test("the event-stream bound mirrors sse.ts", () => {
  assert.ok(source("dashboard/web/src/lib/sse.ts").includes(`export const MAX_SSE_CONNECTIONS = ${MAX_EVENT_STREAMS};`));
});

test("the held executor's log overflows the log viewport at every width", () => {
  // A14 scroll:log-viewport scrolls the held legacy executor (stub-subagent
  // wait-for-signal) of the rollback run. Its log, at a 10px floor under any
  // legible line height, must exceed the whole page at each width by the margin.
  const lines = Number(source("cmd/stub-subagent/main.go").match(/^const heldLogLines = (\d+)$/m)?.[1]);
  for (const v of VIEWPORTS) assert.ok(lines * 10 > v.height + LOG_OVERFLOW_PX, `${lines} lines at ${v.width}x${v.height}`);
});

test("probes are self-contained page functions", () => {
  for (const [name, fn] of Object.entries(probes)) {
    if (typeof fn !== "function") continue;
    // Serialized probes run without module scope; recompiling detached proves they parse alone.
    assert.doesNotThrow(() => new Function(`return (${fn.toString()})`)(), name);
    assert.doesNotMatch(fn.toString(), /\bSOURCE_CONTRACT\b|\bimport\b/, name);
  }
});
