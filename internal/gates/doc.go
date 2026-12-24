/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0
*/

// Package gates holds the operator annotation handshake: approval and
// rejection written on an object and consumed once by its reconciler.
//
// # Annotations
//
//   - AnnotationApprovePrefix = "tideproject.k8s/approve-" (the caller
//     appends a level suffix; SystemExperiment promotion uses "system").
//     Approval counts only when the value is the literal string "true".
//   - AnnotationReject = "tideproject.k8s/reject" (carries a human-readable
//     reason as the value; an empty value is not a rejection).
//
// Approval is one-shot: ConsumeApprove returns a NEW annotation map with the
// approve-* key removed and the caller patches once, so re-triggering the
// gate requires a fresh annotation write. ConsumeReject has the same purity
// contract. This mirrors budget.ConsumeBypass.
package gates
