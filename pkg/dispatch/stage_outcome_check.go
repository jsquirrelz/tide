package dispatch

import "encoding/json"

// StageOutcomeCheckContext binds a separate verifier to a credential-free,
// immutable Stage outcome subject. Subject is the versioned native read model;
// its producer and worker validate it before use. No child claim grants Stage
// acceptance, dispatch or accounting authority.
type StageOutcomeCheckContext struct {
	Version         int             `json:"version"`
	ID              string          `json:"id"`
	InputDigest     string          `json:"inputDigest"`
	Subject         json.RawMessage `json:"subject"`
	IntegrationGate *string         `json:"integrationGate,omitempty"`
}

// StageOutcomeCriterionResult independently resolves one authored obligation.
// All exact criterion IDs must appear once; an overall verdict cannot replace
// missing criteria, failed commands, artifact hashes or no-work evidence.
type StageOutcomeCriterionResult struct {
	ID      string  `json:"id"`
	Verdict Verdict `json:"verdict"`
	Reason  string  `json:"reason"`
}

// StageOutcomeNoWorkResult independently judges the authored no-work rationale.
// An empty child inventory or passing commands cannot substitute for it.
type StageOutcomeNoWorkResult struct {
	Verdict Verdict `json:"verdict"`
	Reason  string  `json:"reason"`
}

// StageOutcomeCheckResult authenticates process results separately from model
// judgements. Completion, settlement and immutable accepted publication remain
// controller obligations after the stopped independent Job is observed.
type StageOutcomeCheckResult struct {
	StageOutcomeCheckContext
	JobUID                string                        `json:"jobUID"`
	CheckedCommit         string                        `json:"checkedCommit"`
	IntegrationGateResult *StageTaskCommandResult       `json:"integrationGateResult,omitempty"`
	Commands              []StageTaskCommandResult      `json:"commands"`
	Artifacts             []StageTaskArtifactCheck      `json:"artifacts"`
	Criteria              []StageOutcomeCriterionResult `json:"criteria"`
	NoWork                *StageOutcomeNoWorkResult     `json:"noWork,omitempty"`
}
