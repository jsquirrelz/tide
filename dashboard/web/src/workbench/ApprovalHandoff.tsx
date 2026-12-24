import { useState } from "react";

export type ApprovalCommand = { command?: string; unavailableReason?: string; actorRequired?: boolean };

export default function ApprovalHandoff({ handoff }: { handoff?: ApprovalCommand }) {
  const [actor, setActor] = useState("");
  const validActor = !!actor.trim() && [...actor].length <= 253;
  const command = handoff?.command && (!handoff.actorRequired || validActor) ? handoff.command + (handoff.actorRequired ? " '--actor' " + "'" + actor.replace(/'/g, "'\"'\"'") + "'" : "") : "";
  const [copyState, setCopyState] = useState("");
  const [copying, setCopying] = useState(false);
  async function copy() {
    if (!command || copying) return;
    setCopying(true);
    try {
      await navigator.clipboard.writeText(command);
      setCopyState("Command copied. No approval was submitted.");
    } catch {
      setCopyState("Clipboard unavailable. Select and copy the command below.");
    } finally {
      setCopying(false);
    }
  }
  return <section aria-label="Approval command">
    <h4>Approval handoff</h4>
    {handoff?.command ? <>
      <p>Run this command with the updated TIDE CLI to record approval for this exact scope snapshot. Changed snapshots are refused; inspect again before retrying.</p>
      {handoff.actorRequired && <label>Approval actor <input aria-label="Approval actor" value={actor} onChange={e => { setActor(e.target.value); setCopyState(""); }} /><span className="tide-muted">Operator-supplied provenance, required by the Stage CLI. Kubernetes RBAC authorizes the write.</span></label>}
      <button type="button" onClick={() => void copy()} disabled={copying || !command}>Copy approval command</button>
      <p role="status">{copyState}</p>
      <pre tabIndex={0} aria-label="Exact approval command">{command || "Enter an approval actor to prepare the exact command."}</pre>
      <p className="tide-muted">The controller must consume the signal and evaluate other holds. Copying does not run the command or change observed state.</p>
    </> : <p className="tide-muted">{handoff?.unavailableReason ?? "Exact approval handoff unavailable in this snapshot."}</p>}
  </section>;
}
