package dispatch

// StageTaskCheckContext binds an independent native check to the retained
// executor input and exact integration parents. The Job caller still owns
// current admission, reservations, credentials and suspended activation.
type StageTaskCheckContext struct {
	Version         int     `json:"version"`
	ID              string  `json:"id"`
	ExecutorID      string  `json:"executorID"`
	ExecutorJobUID  string  `json:"executorJobUID"`
	InputDigest     string  `json:"inputDigest"`
	BaseCommit      string  `json:"baseCommit"`
	CandidateCommit string  `json:"candidateCommit"`
	IntegrationGate *string `json:"integrationGate,omitempty"`
}

// StageTaskCommandResult records a process exit captured outside model tools.
type StageTaskCommandResult struct {
	Command  string `json:"command"`
	ExitCode int    `json:"exitCode"`
}

// StageTaskArtifactCheck hashes regular committed bytes at CheckedCommit.
type StageTaskArtifactCheck struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

// StageTaskCheckResult is evidence from the native check worker, never Task
// acceptance by itself. The controller must authenticate the stopped Job,
// immutable input, output and usage before retaining an acceptance receipt.
type StageTaskCheckResult struct {
	StageTaskCheckContext
	JobUID                string                   `json:"jobUID"`
	CheckedCommit         string                   `json:"checkedCommit"`
	IntegrationGateResult *StageTaskCommandResult  `json:"integrationGateResult,omitempty"`
	Commands              []StageTaskCommandResult `json:"commands"`
	Artifacts             []StageTaskArtifactCheck `json:"artifacts"`
}
