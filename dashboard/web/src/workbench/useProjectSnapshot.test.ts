import { act, renderHook, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { useProjectSnapshot } from "./useProjectSnapshot";

afterEach(() => { vi.unstubAllGlobals(); vi.useRealTimers(); });
const a = { name: "same", namespace: "a", uid: "a-1" };
const b = { name: "same", namespace: "b", uid: "b-1" };
function reply(scope = a) {
  return { ok: true, json: async () => ({ ...scope, topologyMode: "stages", phase: "Running", budget: { currentSpend: 123 } }) };
}

it("aborts obsolete requests and ignores late responses even when transport ignores abort", async () => {
  let finishA!: (value: unknown) => void;
  const fetcher = vi.fn().mockImplementationOnce(() => new Promise(resolve => { finishA = resolve; })).mockResolvedValueOnce(reply(b)).mockResolvedValueOnce({ ok: true, json: async () => ({ projectUid: b.uid, namespace: b.namespace, scopes: [{ ...b, kind: "Project", state: "Running", conditions: [] }] }) });
  vi.stubGlobal("fetch", fetcher);
  const hook = renderHook(({ scope }) => useProjectSnapshot(scope, 0), { initialProps: { scope: a } });
  hook.rerender({ scope: b });
  expect(fetcher.mock.calls[0][1].signal.aborted).toBe(true);
  await waitFor(() => expect(hook.result.current?.state).toBe("current"));
  await act(async () => finishA(reply(a)));
  expect(hook.result.current?.scope).toEqual(b);
  expect(hook.result.current?.data?.root.key.uid).toBe("b-1");
  expect(fetcher.mock.calls[1][0]).toContain("namespace=b");
});

it("refuses a replacement run with the same name and never exposes its costs", async () => {
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(reply({ ...a, uid: "replacement" })));
  const hook = renderHook(() => useProjectSnapshot(a, 0));
  await waitFor(() => expect(hook.result.current?.state).toBe("error"));
  expect(hook.result.current?.error).toMatch(/identity changed/);
  expect(hook.result.current?.data).toBeUndefined();
});

it("keeps the run's last snapshot through a failed poll, but never across a replacement", async () => {
  vi.useFakeTimers();
  const inventory = { ok: true, json: async () => ({ projectUid: a.uid, namespace: a.namespace, scopes: [{ ...a, kind: "Project", state: "Running", conditions: [], dependsOn: [] }] }) };
  vi.stubGlobal("fetch", vi.fn()
    .mockResolvedValueOnce(reply(a)).mockResolvedValueOnce(inventory)
    .mockRejectedValueOnce(new TypeError("Failed to fetch"))
    .mockResolvedValueOnce(reply(a)).mockResolvedValueOnce(inventory)
    .mockResolvedValueOnce(reply({ ...a, uid: "replacement" })));
  const hook = renderHook(() => useProjectSnapshot(a, 0));
  await act(async () => {});
  expect(hook.result.current?.state).toBe("current");
  const fetchedAt = hook.result.current?.fetchedAt;
  await act(async () => { await vi.advanceTimersByTimeAsync(5000); });
  expect(hook.result.current?.state).toBe("error");
  expect(hook.result.current?.error).toBe("Failed to fetch");
  expect(hook.result.current?.data?.root.key.uid).toBe(a.uid);
  expect(hook.result.current?.fetchedAt).toBe(fetchedAt);
  await act(async () => { await vi.advanceTimersByTimeAsync(5000); });
  expect(hook.result.current?.state).toBe("current");
  await act(async () => { await vi.advanceTimersByTimeAsync(5000); });
  expect(hook.result.current?.error).toMatch(/identity changed/);
  expect(hook.result.current?.data).toBeUndefined();
  hook.unmount();
});

it("uses native Stage topology and current inventory state for Stage Projects", async () => {
  const stage = { kind: "Stage", name: "stage-name", title: "Ship the feature", uid: "stage-uid", parentUid: a.uid, state: "PlanningCompleted", conditions: [] };
  vi.stubGlobal("fetch", vi.fn()
    .mockResolvedValueOnce({ ok: true, json: async () => ({ ...a, topologyMode: "stages", phase: "", budget: { currentSpend: 123 } }) })
    .mockResolvedValueOnce({ ok: true, json: async () => ({ projectUid: a.uid, namespace: a.namespace, scopes: [{ ...a, kind: "Project", state: "StageRuntimeUnavailable", conditions: [] }, stage] }) }));
  const hook = renderHook(() => useProjectSnapshot(a, 0));
  await waitFor(() => expect(hook.result.current?.state).toBe("current"));
  expect(hook.result.current?.data?.disclosure).toMatch(/Stage project/);
  expect(hook.result.current?.data?.root.state).toBe("StageRuntimeUnavailable");
  expect(hook.result.current?.data?.scopes[1].title).toBe(stage.title);
});

it("refreshes newly materialized scopes without clearing the current snapshot or overlapping reads", async () => {
 vi.useFakeTimers();
 let inventoryReads=0;
 let release!: (value:unknown)=>void;
 const inventory=()=>({ok:true,json:async()=>({projectUid:a.uid,namespace:a.namespace,scopes:[{...a,kind:"Project",state:"Running",conditions:[]},...(inventoryReads>1?[{kind:"Task",name:"new-task",uid:"task-uid",parentUid:a.uid,state:"Pending",conditions:[]}]:[])]})});
 const fetcher=vi.fn().mockImplementation((url:string)=>{
  if(url.includes("/scopes?")){inventoryReads++;return inventory();}
  if(inventoryReads===1)return new Promise(resolve=>{release=resolve;});
  return reply(a);
 });
 vi.stubGlobal("fetch",fetcher);
 const hook=renderHook(()=>useProjectSnapshot(a,0));
 await act(async()=>{});
 expect(hook.result.current?.data?.scopes).toHaveLength(1);
 await act(async()=>{await vi.advanceTimersByTimeAsync(5000);});
 expect(fetcher).toHaveBeenCalledTimes(3);
 expect(hook.result.current?.state).toBe("current");
 expect(hook.result.current?.data?.scopes).toHaveLength(1);
 await act(async()=>{await vi.advanceTimersByTimeAsync(15000);});
 expect(fetcher).toHaveBeenCalledTimes(3);
 await act(async()=>{release(reply(a));});
 expect(hook.result.current?.data?.scopes).toHaveLength(2);
 hook.unmount();
 expect(vi.getTimerCount()).toBe(0);
});

it("refuses a legacy-topology Project instead of rendering its hierarchy", async () => {
  const fetcher = vi.fn().mockResolvedValue({ ok: true, json: async () => ({ ...a, topologyMode: "legacy", phase: "Running", budget: { currentSpend: 0 } }) });
  vi.stubGlobal("fetch", fetcher);
  const hook = renderHook(() => useProjectSnapshot(a, 0));
  await waitFor(() => expect(hook.result.current?.state).toBe("error"));
  expect(hook.result.current?.error).toMatch(/Legacy topology is unsupported/);
  expect(fetcher.mock.calls.some(([url]) => String(url).includes("/scopes?"))).toBe(false);
});
