package controller

import "sigs.k8s.io/controller-runtime/pkg/client"

// jobExecutionAuthority shares read-only credential and workspace provenance
// between Stage planner and Task executor admission. It grants no dispatch.
type jobExecutionAuthority struct {
	Reader     client.Reader
	SigningKey []byte
}

func (r *StageReconciler) jobAuthority() jobExecutionAuthority {
	return jobExecutionAuthority{Reader: r.APIReader, SigningKey: r.Deps.SigningKey}
}

func (r *TaskReconciler) jobAuthority() jobExecutionAuthority {
	return jobExecutionAuthority{Reader: r.Deps.CompletionReader, SigningKey: r.Deps.SigningKey}
}
