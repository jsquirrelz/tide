import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import ActivityPane from "./ActivityPane";
import { projectSelection } from "./identity";

afterEach(() => { vi.useRealTimers(); vi.unstubAllGlobals(); });

it("skips the current pane's event actions without changing selection or hiding events", async () => {
  const project = { name: "a", namespace: "ns", uid: "a-uid" };
  const events = ["first", "last"].map(uid => ({
    uid, scope: { kind: "Task", name: uid, uid }, reason: "Started", time: "2026-12-16T11:00:00Z", count: 1,
  }));
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok: true, json: async () => ({ projectUid: project.uid, namespace: "ns", events }) }));
  const onSelect = vi.fn();
  const pane = <ActivityPane selection={projectSelection(project)} onSelect={onSelect} />;
  render(<>{pane}{pane}</>);
  await waitFor(() => expect(screen.getAllByText("Task/last")).toHaveLength(2));

  const skip = screen.getAllByRole("button", { name: "Skip events" })[1];
  fireEvent.click(skip);
  const end = screen.getAllByText("End of activity")[1];
  expect(end).toHaveFocus();
  expect(end.tabIndex).toBe(-1);
  expect(skip.compareDocumentPosition(screen.getAllByText("Task/first")[1]) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  expect(screen.getAllByText("Task/last")[1].compareDocumentPosition(end) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  expect(onSelect).not.toHaveBeenCalled();

  fireEvent.change(screen.getAllByLabelText("Search activity")[1], { target: { value: "absent" } });
  expect(screen.getAllByRole("button", { name: "Skip events" })).toHaveLength(1);
});

it("freezes paused activity and never labels it as another Project's events", async () => {
 const project={name:"a",namespace:"ns",uid:"a-uid"};
 const onSelect=vi.fn();
 vi.stubGlobal("fetch",vi.fn().mockResolvedValue({ok:true,json:async()=>({projectUid:project.uid,namespace:"ns",coverage:"retained",events:[{uid:"e",scope:{kind:"Task",name:"task",uid:"task-uid"},reason:"Held",message:"waiting for approval",source:"controller",count:2,type:"Normal",time:"2026-09-14T00:00:00Z"}]})}));
 const view=render(<ActivityPane selection={projectSelection(project)} onSelect={onSelect}/>);
 await screen.findByText("waiting for approval");
 fireEvent.click(screen.getByRole("button",{name:"Task/task"}));
 expect(onSelect).toHaveBeenCalledWith({resource:{project,kind:"Task",name:"task",uid:"task-uid"}});
 fireEvent.click(screen.getByRole("button",{name:"Pause activity"}));
 const status=screen.getByRole("status",{name:"Activity state"});const original=status.textContent;
 view.rerender(<ActivityPane selection={projectSelection({...project,uid:"replacement"})} onSelect={onSelect}/>);
 await waitFor(()=>expect(screen.queryByText("waiting for approval")).not.toBeInTheDocument());
 expect(screen.getByText(/Resume to load/)).toBeInTheDocument();
 expect(status.textContent).not.toBe(original);expect(status).toHaveTextContent("replacement");
});
it("announces loading, following and pause without announcing event payloads or ordinary polls", async () => {
 vi.useFakeTimers();const project={name:"a",namespace:"ns",uid:"a-uid"};let sequence=0;
 const fetch=vi.fn().mockImplementation(async()=>({ok:true,json:async()=>({projectUid:project.uid,namespace:"ns",coverage:`coverage ${++sequence}`,events:[{uid:"e",scope:{kind:"Task",name:"task",uid:"task-uid"},reason:"Held",message:`payload ${sequence}`,source:"controller",count:sequence,type:"Normal",time:`2026-09-14T00:00:0${sequence}Z`}]})}));vi.stubGlobal("fetch",fetch);
 render(<ActivityPane selection={projectSelection(project)} onSelect={vi.fn()}/>);
 const status=screen.getByRole("status",{name:"Activity state"});expect(status).toHaveTextContent(/Loading.*ns\/a/i);expect(status).toHaveAttribute("aria-live","polite");expect(status).toHaveAttribute("aria-atomic","true");
 await act(async()=>{});expect(status).toHaveTextContent(/Following/);const text=status.textContent;
 await act(async()=>{await vi.advanceTimersByTimeAsync(5000);});expect(fetch).toHaveBeenCalledTimes(2);expect(status.textContent).toBe(text);expect(screen.getByText("payload 2")).toBeInTheDocument();expect(status).not.toHaveTextContent(/payload|coverage|retained|occurrence/);expect(screen.getByRole("list",{name:"Domain activity"}).closest("[aria-live]")).toBeNull();
 const checkbox=screen.getByRole("checkbox",{name:"Announce activity state"});checkbox.focus();expect(checkbox).toHaveFocus();fireEvent.click(checkbox);expect(status).toHaveAttribute("aria-live","off");expect(fetch).toHaveBeenCalledTimes(2);
 fireEvent.click(screen.getByRole("button",{name:"Pause activity"}));expect(status).toHaveTextContent(/Paused snapshot/);
 await act(async()=>{await vi.advanceTimersByTimeAsync(5000);});expect(fetch).toHaveBeenCalledTimes(2);expect(screen.getByText("payload 2")).toBeInTheDocument();
 fireEvent.click(screen.getByRole("button",{name:"Follow activity"}));await act(async()=>{});expect(fetch).toHaveBeenCalledTimes(3);expect(status).toHaveTextContent(/Following/);expect(status).toHaveAttribute("aria-live","off");
});
it("reports unavailable activity once and preserves announcement preference across run changes", async () => {
 const project={name:"a",namespace:"ns",uid:"a-uid"};vi.stubGlobal("fetch",vi.fn().mockResolvedValue({ok:false,status:503}));
 const view=render(<ActivityPane selection={projectSelection(project)} onSelect={vi.fn()}/>);
 const status=screen.getByRole("status",{name:"Activity state"});await waitFor(()=>expect(status).toHaveTextContent(/unavailable.*503/i));expect(screen.getAllByRole("status")).toHaveLength(1);
 fireEvent.click(screen.getByRole("checkbox",{name:"Announce activity state"}));
 view.rerender(<ActivityPane selection={projectSelection({...project,name:"replacement",uid:"replacement-uid"})} onSelect={vi.fn()}/>);
 expect(status).toHaveTextContent("ns/replacement");expect(status).toHaveAttribute("aria-live","off");await waitFor(()=>expect(status).toHaveTextContent(/503/));
 fireEvent.click(screen.getByRole("button",{name:"Pause activity"}));expect(status).toHaveTextContent(/Paused snapshot.*Unavailable.*503/);
});

it("opens only the exact container named by the Pod event and keeps Job events unbound", async () => {
  const project = { name: "a", namespace: "ns", uid: "a-uid" };
  const scope = { kind: "Task", name: "work", uid: "task-uid" };
  const job = { jobName: "verify", jobUid: "original" };
  const pod = { ...job, podName: "worker", podUid: "original-pod", container: "subagent" };
  const event = { scope, reason: "Started", message: "Started container", time: "2026-12-16T11:00:00Z", count: 1 };
  const events = [{ ...event, uid: "first", dispatch: pod }, { ...event, uid: "second", dispatch: job }];
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok: true, json: async () => ({ projectUid: project.uid, namespace: project.namespace, events }) }));
  const onSelect = vi.fn();
  render(<ActivityPane selection={projectSelection(project)} onSelect={onSelect} />);
  const button = await screen.findByRole("button", { name: "View subagent logs" });
  fireEvent.click(button);
  const resource = { project, ...scope };
  expect(onSelect).toHaveBeenCalledWith(expect.objectContaining({ resource, dispatch: { ...pod, owner: resource } }));
  fireEvent.change(screen.getByLabelText("Search activity"), { target: { value: "worker" } });
  expect(screen.getAllByText("Started container")).toHaveLength(1);
});
