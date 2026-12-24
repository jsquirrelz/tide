import { act, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import LogConsole, { appendLog } from "./LogConsole";
import type { WorkbenchSelection } from "./identity";

class Source {
  static instances: Source[] = [];
  onopen: (() => void) | null = null;
  onmessage: ((event: MessageEvent) => void) | null = null;
  onerror: (() => void) | null = null;
  listeners = new Map<string, (event: MessageEvent) => void>();
  close = vi.fn();
  constructor(public url: string) { Source.instances.push(this); }
  addEventListener(type: string, callback: (event: MessageEvent) => void) { this.listeners.set(type, callback); }
  terminal(type: string, data = "") { this.listeners.get(type)?.(new MessageEvent(type, { data })); }
}
const resource = { project: { name: "project", namespace: "ns", uid: "project-uid" }, kind: "Task" as const, name: "task", uid: "task-uid" };
const selection: WorkbenchSelection = { resource, dispatch: { owner: resource, jobName: "job", jobUid: "job-uid", podName: "pod", podUid: "pod-uid", container: "subagent" } };
beforeEach(() => { Source.instances = []; vi.stubGlobal("EventSource", Source); vi.useFakeTimers(); });
afterEach(() => { vi.useRealTimers(); vi.unstubAllGlobals(); });

it("ignores late log, terminal and transport callbacks from the previous connection", () => {
  render(<LogConsole selection={selection} onSelect={vi.fn()} />);
  const previous = Source.instances[0];
  fireEvent.click(screen.getByRole("button", { name: "Reconnect" }));
  const current = Source.instances[1];
  act(() => {
    current.onopen?.();
    current.onmessage?.(new MessageEvent("message", { data: "fresh line" }));
    previous.onmessage?.(new MessageEvent("message", { data: "stale line" }));
    previous.terminal("ended");
    previous.onerror?.();
    vi.advanceTimersByTime(60000);
  });
  expect(screen.getByLabelText("Logs from pod/subagent").textContent).toBe("fresh line");
  expect(screen.getByRole("status", { name: "Log stream state" })).toHaveTextContent("connected");
  expect(previous.close).toHaveBeenCalledOnce();
  expect(current.close).not.toHaveBeenCalled();
  expect(Source.instances).toHaveLength(2);
});

it("replaces the buffer with the tail the server re-sends after an automatic reconnect", () => {
  render(<LogConsole selection={selection} onSelect={vi.fn()} />);
  const first = Source.instances[0];
  act(() => {
    first.onopen?.();
    for (const data of ["line 1", "line 2"]) first.onmessage?.(new MessageEvent("message", { data }));
    first.onerror?.();
    vi.advanceTimersByTime(1000);
  });
  const second = Source.instances[1];
  act(() => {
    second.onopen?.();
    for (const data of ["line 1", "line 2", "line 3"]) second.onmessage?.(new MessageEvent("message", { data }));
  });
  expect(screen.getByLabelText("Logs from pod/subagent").textContent).toBe("line 1\nline 2\nline 3");
  expect(screen.getByText("3 retained lines")).toBeInTheDocument();
});

it("bounds long lines and aggregate retention while keeping the newest output", () => {
  let lines: string[] = [];
  for (let i = 0; i < 1100; i++) lines = appendLog(lines, `${i}`);
  expect(lines).toHaveLength(1000);
  expect(lines[0]).toBe("100");
  for (let i = 0; i < 100; i++) lines = appendLog(lines, "x".repeat(20000));
  expect(lines.reduce((sum, line) => sum + line.length, 0)).toBeLessThanOrEqual(524288);
  expect(lines.at(-1)).toMatch(/\[line truncated\]$/);
});

it("announces source and connection state without incoming payloads or retention counts", () => {
 render(<LogConsole selection={selection} onSelect={vi.fn()} />);
 const status=screen.getByRole("status",{name:"Log stream state"});
 expect(status).toHaveAttribute("aria-live","polite");expect(status).toHaveAttribute("aria-atomic","true");
 expect(status).toHaveTextContent(/pod\/subagent.*connecting/i);
 const source=Source.instances[0];act(()=>source.onopen?.());expect(status).toHaveTextContent(/connected/i);
 const before=status.textContent;
 act(()=>{source.onmessage?.(new MessageEvent("message",{data:"private log payload"}));source.onmessage?.(new MessageEvent("message",{data:"second payload"}));});
 expect(status.textContent).toBe(before);expect(status).not.toHaveTextContent(/payload|retained/);
 expect(screen.getByLabelText("Logs from pod/subagent")).toHaveTextContent("private log payload");
 expect(screen.getByLabelText("Logs from pod/subagent").closest("[aria-live]" )).toBeNull();
 expect(screen.getByText("2 retained lines")).toBeInTheDocument();
 act(()=>source.onerror?.());expect(status).toHaveTextContent(/reconnecting/i);
 act(()=>vi.advanceTimersByTime(1000));
 expect(Source.instances).toHaveLength(2);
 expect(Source.instances[1].url).toBe(source.url);
});
it.each([["ended","Ended"],["idle-timeout","Closed after idle timeout"],["source-error","Source error"]])("announces terminal %s once without automatic reconnect", (event,text) => {
 render(<LogConsole selection={selection} onSelect={vi.fn()} />);
 const source=Source.instances[0];act(()=>source.terminal(event,JSON.stringify({error:"source unavailable detail"})));
 const status=screen.getByRole("status",{name:"Log stream state"});expect(status).toHaveTextContent(text);
 expect(screen.getAllByRole("status")).toHaveLength(1);
 if(event==="source-error")expect(status).toHaveTextContent("source unavailable detail");
 act(()=>vi.advanceTimersByTime(31000));expect(Source.instances).toHaveLength(1);expect(source.close).toHaveBeenCalledOnce();
});
it("keeps announcement-off across exact source switches without reconnecting or pausing", () => {
 const view=render(<LogConsole selection={selection} onSelect={vi.fn()} />);
 const checkbox=screen.getByRole("checkbox",{name:"Announce log state"});checkbox.focus();expect(checkbox).toHaveFocus();fireEvent.click(checkbox);
 expect(screen.getByRole("status",{name:"Log stream state"})).toHaveAttribute("aria-live","off");
 expect(screen.getByRole("checkbox",{name:"Follow"})).toBeChecked();expect(screen.getByRole("button",{name:"Pause display"})).toBeInTheDocument();expect(Source.instances).toHaveLength(1);
 const initialStatus=screen.getByRole("status",{name:"Log stream state"}).textContent;
 const next={...selection,dispatch:{...selection.dispatch!,podUid:"next-uid"}};
 view.rerender(<LogConsole selection={next} onSelect={vi.fn()} />);
 expect(Source.instances).toHaveLength(2);expect(Source.instances[0].close).toHaveBeenCalledOnce();
 expect(screen.getByRole("checkbox",{name:"Announce log state"})).not.toBeChecked();
 expect(screen.getByRole("status",{name:"Log stream state"})).toHaveAttribute("aria-live","off");
 expect(screen.getByRole("status",{name:"Log stream state"}).textContent).not.toBe(initialStatus);
 expect(screen.getByRole("status",{name:"Log stream state"})).toHaveTextContent("next-uid");
 fireEvent.click(checkbox);expect(Source.instances).toHaveLength(2);expect(screen.getByRole("status",{name:"Log stream state"})).toHaveAttribute("aria-live","polite");
});
it("announces display pause while buffering and preserves explicit reconnect semantics", () => {
 render(<LogConsole selection={selection} onSelect={vi.fn()} />);
 const source=Source.instances[0];act(()=>source.onmessage?.(new MessageEvent("message",{data:"before pause"})));
 fireEvent.click(screen.getByRole("button",{name:"Pause display"}));
 const status=screen.getByRole("status",{name:"Log stream state"});expect(status).toHaveTextContent(/display paused/i);const paused=status.textContent;
 act(()=>source.onmessage?.(new MessageEvent("message",{data:"during pause"})));
 expect(status.textContent).toBe(paused);expect(screen.getByLabelText("Logs from pod/subagent")).not.toHaveTextContent("during pause");expect(screen.getByText("2 retained lines")).toBeInTheDocument();
 fireEvent.click(screen.getByRole("button",{name:"Resume display"}));expect(status).not.toHaveTextContent(/display paused/);expect(screen.getByLabelText("Logs from pod/subagent")).toHaveTextContent("during pause");
 act(()=>source.terminal("source-error",JSON.stringify({error:"x".repeat(1000)})));expect(status.textContent!.length).toBeLessThan(500);
 fireEvent.click(screen.getByRole("button",{name:"Reconnect"}));expect(Source.instances).toHaveLength(2);expect(status).toHaveTextContent(/connecting/i);expect(status).not.toHaveTextContent(/Source error/);expect(screen.getByText("0 retained lines")).toBeInTheDocument();
});
it("exposes unbound source status and silences it explicitly", () => {
 render(<LogConsole selection={{resource}} onSelect={vi.fn()} />);
 expect(screen.getByRole("status",{name:"Log stream state"})).toHaveTextContent(/Select an exact Pod/);
 fireEvent.click(screen.getByRole("checkbox",{name:"Announce log state"}));expect(screen.getByRole("status",{name:"Log stream state"})).toHaveAttribute("aria-live","off");expect(Source.instances).toHaveLength(0);
});
it.each(["not json",JSON.stringify({error:{unexpected:"shape"}})])("keeps malformed terminal errors readable and bounded: %s", data => {
 render(<LogConsole selection={selection} onSelect={vi.fn()} />);
 act(()=>Source.instances[0].terminal("source-error",data));
 expect(screen.getByRole("status",{name:"Log stream state"})).toHaveTextContent("Source error · Source unavailable");
 expect(screen.getAllByRole("status")).toHaveLength(1);
});
it("log panes bound to the same exact source share one stream, and a later pane gets its tail", () => {
 render(<LogConsole selection={selection} onSelect={vi.fn()} />);
 const source=Source.instances[0];
 act(()=>{source.onopen?.();for(const data of ["tail 1","tail 2"])source.onmessage?.(new MessageEvent("message",{data}));});
 render(<LogConsole selection={selection} onSelect={vi.fn()} />);
 expect(Source.instances).toHaveLength(1);
 const viewports=screen.getAllByLabelText("Logs from pod/subagent");
 expect(viewports.map(v=>v.textContent)).toEqual(["tail 1\ntail 2","tail 1\ntail 2"]);
 act(()=>source.onmessage?.(new MessageEvent("message",{data:"live 3"})));
 expect(screen.getAllByLabelText("Logs from pod/subagent").map(v=>v.textContent)).toEqual(["tail 1\ntail 2\nlive 3","tail 1\ntail 2\nlive 3"]);
});
