import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import ActivityPane from "./ActivityPane";
import { projectSelection } from "./identity";

afterEach(() => { vi.unstubAllGlobals(); });
it("freezes paused activity and never labels it as another Project's events", async () => {
 const project={name:"a",namespace:"ns",uid:"a-uid"};
 const onSelect=vi.fn();
 vi.stubGlobal("fetch",vi.fn().mockResolvedValue({ok:true,json:async()=>({projectUid:project.uid,namespace:"ns",coverage:"retained",events:[{uid:"e",scope:{kind:"Task",name:"task",uid:"task-uid"},reason:"Held",message:"waiting for approval",source:"controller",count:2,type:"Normal",time:"2026-09-14T00:00:00Z"}]})}));
 const view=render(<ActivityPane selection={projectSelection(project)} onSelect={onSelect}/>);
 await screen.findByText("waiting for approval");
 fireEvent.click(screen.getByRole("button",{name:"Task/task"}));
 expect(onSelect).toHaveBeenCalledWith({resource:{project,kind:"Task",name:"task",uid:"task-uid"}});
 fireEvent.click(screen.getByRole("button",{name:"Pause activity"}));
 view.rerender(<ActivityPane selection={projectSelection({...project,uid:"replacement"})} onSelect={onSelect}/>);
 await waitFor(()=>expect(screen.queryByText("waiting for approval")).not.toBeInTheDocument());
 expect(screen.getByText(/Resume to load/)).toBeInTheDocument();
});
