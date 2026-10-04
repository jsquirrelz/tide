import { expect, it } from "vitest";
import { appendLog } from "./LogConsole";

it("bounds long lines and aggregate retention while keeping the newest output", () => {
  let lines: string[] = [];
  for (let i = 0; i < 1100; i++) lines = appendLog(lines, `${i}`);
  expect(lines).toHaveLength(1000);
  expect(lines[0]).toBe("100");
  for (let i = 0; i < 100; i++) lines = appendLog(lines, "x".repeat(20000));
  expect(lines.reduce((sum, line) => sum + line.length, 0)).toBeLessThanOrEqual(524288);
  expect(lines.at(-1)).toMatch(/\[line truncated\]$/);
});
