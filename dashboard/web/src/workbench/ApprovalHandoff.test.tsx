import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import ApprovalHandoff from "./ApprovalHandoff";

afterEach(() => { vi.unstubAllGlobals(); });
it("copies the exact command without submitting approval", async () => {
  const writeText = vi.fn().mockResolvedValue(undefined);
  const fetch = vi.fn();
  vi.stubGlobal("navigator", { clipboard: { writeText } });
  vi.stubGlobal("fetch", fetch);
  const command = "'tide' 'approve' 'p' '--target' 'task/t' '--expected-uid' 'u' '--resource-version' '8'";
  render(<ApprovalHandoff handoff={{ command }} />);
  fireEvent.click(screen.getByRole("button", { name: "Copy approval command" }));
  await screen.findByText("Command copied. No approval was submitted.");
  expect(writeText).toHaveBeenCalledWith(command);
  expect(fetch).not.toHaveBeenCalled();
  expect(screen.getByLabelText("Exact approval command")).toHaveTextContent(command);
});
it("keeps the command selectable when clipboard access fails", async () => {
  vi.stubGlobal("navigator", { clipboard: { writeText: vi.fn().mockRejectedValue(new Error("denied")) } });
  render(<ApprovalHandoff handoff={{ command: "exact command" }} />);
  fireEvent.click(screen.getByRole("button", { name: "Copy approval command" }));
  await screen.findByText("Clipboard unavailable. Select and copy the command below.");
  expect(screen.getByLabelText("Exact approval command")).toHaveTextContent("exact command");
});
it("explains unavailable eligibility without offering an action", () => {
  render(<ApprovalHandoff handoff={{ unavailableReason: "The selected scope is not awaiting approval." }} />);
  expect(screen.queryByRole("button")).not.toBeInTheDocument();
  expect(screen.getByText("The selected scope is not awaiting approval.")).toBeInTheDocument();
});
it("requires operator provenance and quotes Stage actor text as shell data",async()=>{
 const writeText=vi.fn().mockResolvedValue(undefined);const fetch=vi.fn();
 vi.stubGlobal("navigator",{clipboard:{writeText}});vi.stubGlobal("fetch",fetch);
 render(<ApprovalHandoff handoff={{command:"'tide' 'approve' 'stage/outcome' '--revision' '3'",actorRequired:true}}/>);
 expect(screen.getByRole("button",{name:"Copy approval command"})).toBeDisabled();
 fireEvent.change(screen.getByLabelText("Approval actor"),{target:{value:"reviewer's $(literal)"}});
 fireEvent.click(screen.getByRole("button",{name:"Copy approval command"}));
 await screen.findByText("Command copied. No approval was submitted.");
 expect(writeText).toHaveBeenCalledWith("'tide' 'approve' 'stage/outcome' '--revision' '3' '--actor' 'reviewer'\"'\"'s $(literal)'");
 expect(fetch).not.toHaveBeenCalled();
});
