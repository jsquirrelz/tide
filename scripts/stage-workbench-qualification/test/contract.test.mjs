// Every selector, label and route the drivers rely on must exist in the
// frontend or router source, so a rename fails here before a live run.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { MAX_EVENT_STREAMS, ROLE_LABELS } from "../lib/checks.mjs";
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

test("probes are self-contained page functions", () => {
  for (const [name, fn] of Object.entries(probes)) {
    if (typeof fn !== "function") continue;
    // Serialized probes run without module scope; recompiling detached proves they parse alone.
    assert.doesNotThrow(() => new Function(`return (${fn.toString()})`)(), name);
    assert.doesNotMatch(fn.toString(), /\bSOURCE_CONTRACT\b|\bimport\b/, name);
  }
});
