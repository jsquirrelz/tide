export type ArtifactRef = { sourceUID?: string; commit: string; path: string; sha256: string; executionID?: string };
type Revision = { revision: number; planDigest: string };
type Admission = { key: Revision; seal?: string; effectivePolicyDigest: string; admittedAt?: string };
type Attempt = { id: string; state: string; attempt: number; jobUID?: string; input: ArtifactRef; output?: ArtifactRef; settled?: boolean; settledCostCents?: number };
export type NativeInspection = {
 scope: { kind: string; name: string; uid: string }; parent?: { name: string; uid: string; revision: number; planDigest: string; childKey: string };
 plan?: { revision: number; digest: string; childMode: string; artifact?: ArtifactRef; childrenManifest?: ArtifactRef; acceptance: { id: string; description: string; checkRefs?: ArtifactRef[] }[]; noWork?: { reason: string; evidenceRefs: ArtifactRef[] } };
 pending?: Admission; admitted?: Admission; approval?: { key: Revision; actor: string; approvedAt: string; artifactHash: string; effectivePolicyDigest: string };
 approvalMatches: boolean; admissionMatches: boolean;
 policy: { policy: Record<string, Record<string, unknown>>; sources: Record<string, { kind: string; name?: string; uid?: string }> }; policyDigest: string;
 planner?: Attempt; outcome?: Attempt; executor?: Attempt; check?: Attempt; commands: string[]; requiredArtifacts: string[]; contractError?: string;
};
function Artifact({ value }: { value: ArtifactRef }) {
 return <pre tabIndex={0}>{`${value.path}\nCommit ${value.commit}\nSHA-256 ${value.sha256}${value.sourceUID ? `\nSource UID ${value.sourceUID}` : ""}${value.executionID ? `\nAttempt ${value.executionID}` : ""}`}</pre>;
}
function Execution({ role, attempt }: { role: string; attempt?: Attempt }) {
 return <section aria-label={`${role} receipt`}><h4>{role} attempt</h4>{attempt ? <>
 <dl className="tide-budget-totals"><dt>Receipt state</dt><dd>{attempt.state}</dd><dt>Attempt</dt><dd>{attempt.attempt}</dd><dt>Job UID</dt><dd>{attempt.jobUID || "No Job bound"}</dd></dl>
 <p>Accounting: {attempt.settled ? `settled · exact charge: ${attempt.settledCostCents === undefined ? "unavailable" : `${attempt.settledCostCents} cents`}` : "not acknowledged"}</p>
 <details><summary>Attempt identity and input</summary><code>{attempt.id}</code><Artifact value={attempt.input} /></details>
 {attempt.output && <details><summary>Output provenance</summary><Artifact value={attempt.output} /></details>}
 </> : <p>{role === "Independent check" ? "An independent check attempt has not been recorded." : `No ${role.toLowerCase()} attempt recorded.`}</p>}</section>;
}
export default function NativeScopeInspection({ data, kind }: { data: NativeInspection; kind: string }) {
 const plan=data.plan;
 return <>
 <p className="tide-muted">Stage approval binds a Project UID, Stage UID, revision, plan artifact and policy digest. A matching record permits further admission checks; it does not establish acceptance.</p>
 {kind !== "Project" && <section aria-label="Stage revision"><h4>{data.scope.name} · plan revision</h4>
 {plan ? <><dl className="tide-budget-totals"><dt>Revision</dt><dd>{plan.revision}</dd><dt>Child mode</dt><dd>{plan.childMode}</dd><dt>Admission binding</dt><dd>{data.admissionMatches ? "Current sealed binding" : "No matching current seal"}</dd></dl>
 <details><summary>Plan and admission identities</summary><pre>{`Stage UID ${data.scope.uid}\nPlan digest ${plan.digest}\nPolicy digest ${data.policyDigest}\nPending revision ${data.pending?.key.revision ?? "none"}\nAdmitted revision ${data.admitted?.key.revision ?? "none"}\nSeal ${data.admitted?.seal ?? "none"}`}</pre>{plan.artifact && <Artifact value={plan.artifact} />}{plan.childrenManifest && <Artifact value={plan.childrenManifest} />}</details>
 <h4>Acceptance criteria</h4><ul>{plan.acceptance.map(c=><li key={c.id}><strong>{c.id}</strong><p>{c.description}</p>{c.checkRefs?.map((ref,i)=><Artifact key={i} value={ref} />)}</li>)}</ul>
 {plan.noWork && <><h4>Proposed no-work outcome</h4><p>{plan.noWork.reason}</p><p>Acceptance remains required.</p>{plan.noWork.evidenceRefs.map((ref,i)=><Artifact key={i} value={ref} />)}</>}
 </> : <p>No plan revision is published.</p>}
 <p>Revision approval: {data.approval ? data.approvalMatches ? "matching" : "stale or mismatched" : "not recorded"}</p>
 {data.approval && <details><summary>Retained approval</summary><pre>{`${data.approval.actor} · ${data.approval.approvedAt}\nRevision ${data.approval.key.revision}\nDigest ${data.approval.key.planDigest}\nArtifact SHA-256 ${data.approval.artifactHash}\nPolicy digest ${data.approval.effectivePolicyDigest}`}</pre></details>}
 {data.parent && <p>Task membership: Stage UID {data.parent.uid} · revision {data.parent.revision} · child {data.parent.childKey}.</p>}
 </section>}
 <details><summary>Effective authored policies and inheritance sources</summary><p className="tide-muted">Resolved from the built-in defaults, Project and authoritative Stage ancestry. Installation admission limits and active holds remain separate constraints.</p><ul>{Object.entries(data.policy.sources).sort(([a],[b])=>a.localeCompare(b)).map(([path,source])=>{const [group,leaf]=path.split(".");return <li key={path}><strong>{path}</strong><p>{JSON.stringify(data.policy.policy[group]?.[leaf])}</p><small>{source.kind}{source.name && `/${source.name}`}{source.uid && ` · UID ${source.uid}`}</small></li>;})}</ul></details>
 <h4>Resolved acceptance checks</h4>{data.contractError && <p role="status">{data.contractError}</p>}
 {data.commands.length ? data.commands.map((command,i)=><pre key={i}>{command}</pre>) : <p>No verification command in the resolved Stage policy.</p>}
 {!!data.requiredArtifacts.length && <><h4>Required artifact paths</h4><ul>{data.requiredArtifacts.map(path=><li key={path}><code>{path}</code></li>)}</ul></>}
 <p className="tide-muted">These are observed contracts and object receipts. Git content authentication, independent check results, integration and accepted artifact evidence remain distinct from output presence and process exit.</p>
 {kind === "Stage" && <><Execution role="Planner" attempt={data.planner} /><Execution role="Independent outcome" attempt={data.outcome} /></>}
 {kind === "Task" && <><Execution role="Executor" attempt={data.executor} /><Execution role="Independent check" attempt={data.check} /></>}
 </>;
}
