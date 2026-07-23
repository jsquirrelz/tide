import { describe, expect, it } from "vitest";
import type { Node } from "@xyflow/react";

import { computeTidepoolHulls } from "./GlobalExecutionDAGView";

/**
 * computeTidepoolHulls unit tests (Phase 56 FAN-01/D-16 Task 2).
 *
 * Pure-function tests only — no render harness. Mirrors computeBands'
 * bounding-box + PADDING(24) geometry, keyed by tidepool group instead of
 * waveIndex.
 */

function node(id: string, x: number, y: number): Node {
  return {
    id,
    type: "task",
    position: { x, y },
    width: 260,
    height: 64,
    data: {},
  };
}

describe("computeTidepoolHulls", () => {
  it("groups nodes sharing a tidepoolGroup into one bounding-box hull", () => {
    const nodes: Node[] = [
      node("sib-0", 0, 0),
      node("sib-1", 0, 100),
      node("reduce", 300, 50),
    ];
    const groupMap = new Map<string, string>([
      ["sib-0", "group-a"],
      ["sib-1", "group-a"],
      ["reduce", "group-a"],
    ]);

    const hulls = computeTidepoolHulls(nodes, groupMap);

    expect(hulls).toHaveLength(1);
    expect(hulls[0].group).toBe("group-a");
    expect(hulls[0].memberCount).toBe(3);
    // Bounding box: minX=0-24=-24, minY=0-24=-24,
    // maxX=(300+260)+24=584, maxY=(100+64)+24=188.
    expect(hulls[0].bounds).toEqual({
      x: -24,
      y: -24,
      width: 584 - -24,
      height: 188 - -24,
    });
  });

  it("keeps separate groups as separate hulls, sorted by group id", () => {
    const nodes: Node[] = [
      node("z-sib-0", 0, 0),
      node("z-reduce", 100, 0),
      node("a-sib-0", 500, 0),
      node("a-reduce", 600, 0),
    ];
    const groupMap = new Map<string, string>([
      ["z-sib-0", "group-z"],
      ["z-reduce", "group-z"],
      ["a-sib-0", "group-a"],
      ["a-reduce", "group-a"],
    ]);

    const hulls = computeTidepoolHulls(nodes, groupMap);

    expect(hulls).toHaveLength(2);
    // Sorted by group id ascending: group-a before group-z.
    expect(hulls[0].group).toBe("group-a");
    expect(hulls[1].group).toBe("group-z");
    expect(hulls[0].memberCount).toBe(2);
    expect(hulls[1].memberCount).toBe(2);
  });

  it("excludes plain nodes absent from groupMap", () => {
    const nodes: Node[] = [
      node("plain-task", 0, 0),
      node("sib-0", 200, 0),
      node("reduce", 400, 0),
    ];
    const groupMap = new Map<string, string>([
      ["sib-0", "group-a"],
      ["reduce", "group-a"],
      // plain-task intentionally absent.
    ]);

    const hulls = computeTidepoolHulls(nodes, groupMap);

    expect(hulls).toHaveLength(1);
    expect(hulls[0].memberCount).toBe(2);
  });

  it("returns [] for empty input (no-op guard)", () => {
    expect(computeTidepoolHulls([], new Map())).toEqual([]);
  });

  it("returns [] when nodes exist but groupMap has zero entries (plain graph)", () => {
    const nodes: Node[] = [node("t1", 0, 0), node("t2", 100, 0)];
    expect(computeTidepoolHulls(nodes, new Map())).toEqual([]);
  });
});
