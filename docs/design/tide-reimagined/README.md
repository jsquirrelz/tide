# TIDE orchestration workbench

The current concept is an adjustable, dense workspace with six simultaneous panes: project explorer, workflows, agents, streaming logs, activity, and budget.

[Open the interactive workbench](concept.html) · [Spatial site map](sitemap.html) · [Design proposal](proposal.md) · [Component/class contract](components.md)

Adoption work: [Stage adoption specification](stage-adoption-spec.md). It specifies the replacement of Milestone/Phase/Plan with optionally nested Stages; that hierarchy is now removed ([legacy-hierarchy-removal.md](legacy-hierarchy-removal.md)). The fixture concept in this directory still shows the old hierarchy and has not been converted.

The [M2 acceptance reliability plan](m2-acceptance-plan.md) sets out the verifier, regression and repair work, with recorded cases and release criteria.

Open `concept.html` directly in a browser. Keep `workbench.css` and `workbench.js` beside it; no installation or server is required.

## Try the workbench

- Select an agent row or activity event to bind its logs in one click.
- Watch simulated logs and events update; pause the stream or log following independently.
- Switch budget between role, model and scope breakdowns; inspect the session ledger.
- Drag separators to resize panes; use arrow keys on focused separators.
- Drag a panel title onto another panel to swap positions, or use **Panels & layout** to move it between columns.
- Hide, restore or maximize panes. **Escape** restores a maximized view. Footer panel shortcuts restore any pane in one click.
- Choose **Monitor**, **Debug** or **Review**. Layout changes save automatically; **Panels & layout** also supports named saves and loading.
- Open **Reviews** or **Deliverables** without leaving the workbench.

Agent identities, models, costs, events, logs and workflow states are fictional fixtures. The simulated stream runs locally; it does not connect to a cluster. Costs remain a labeled snapshot while logs advance. Approval only copies an example CLI command. Sharing, export and deployment are previews that perform no operations.

The [proposal](proposal.md) distinguishes existing reads from the expanded agent inventory, attribution, collaboration and control APIs needed for the intended product. See [verification](research/verification.md) for checks and limits. The initial sparse concept is retained only in [archive/concept-v1.html](archive/concept-v1.html); its screenshots are historical.

## Production workbench accounting

The application’s `/workbench` route reads Stage scopes, dispatches, logs,
retained Events and Project accounting. It refuses a legacy-topology Project. It is separate from this directory’s
fixture prototype. Full Stage adoption is still in progress; see the
[current acceptance matrix](current-acceptance.md) for present results and the
[adoption record](adoption-record.md) for detailed evidence and history. The
[next delivery](checkpoint-and-next-deliveries.md) is concurrent execution through
acceptance from a reproducible repository build, followed by one measured coding
workflow.

Project limit reads use the manager’s `budget.EffectiveCaps` precedence: a positive
Project field overrides its installation default. Helm supplies both dashboard
and manager with `budget.defaults.absoluteCapCents` and
`budget.defaults.rollingWindowCapCents`. For a standalone dashboard, pass the
matching manager values through `--budget-default-absolute-cap-cents` and
`--budget-default-rolling-window-cap-cents` together. Omit both when they are
unknown; zero explicitly means no installation cap. The UI distinguishes unknown
configuration from unlimited and shows each cap’s source. These values describe
configuration supplied to the dashboard, not an attestation of a manually
modified manager process.

Reservations come from retained dispatch identity and settlement acknowledgements,
not Job running counts. Headroom is calculated separately for each cap from current
recorded charges and outstanding reservations; it does not override ancestor holds
or authorize dispatch. A pending cross-object settlement temporarily withholds the
accounting snapshot to avoid counting its charge and reservation twice.
