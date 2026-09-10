/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package v1alpha3

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// MCPGrantSpec is the immutable manager registration, held in a dedicated
// ledger namespace. Snapshot is bounded serialized dispatch JSON, avoiding
// Kubernetes pruning or rewriting arbitrary approved JSON Schema keywords.
// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="registration is immutable"
// +kubebuilder:validation:XValidation:rule="self.expiresAt > self.issuedAt && self.expiresAt <= self.issuedAt + duration('300s')",message="validity must be positive and at most five minutes"
type MCPGrantSpec struct {
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=2048
	Issuer string `json:"issuer"`
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=262144
	Snapshot string `json:"snapshot"`
	// +kubebuilder:validation:Pattern="^[a-f0-9]{64}$"
	Digest    string      `json:"digest"`
	IssuedAt  metav1.Time `json:"issuedAt"`
	ExpiresAt metav1.Time `json:"expiresAt"`
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=64
	Limit int32 `json:"limit"`
}

// MCPGrantStatus is consumed capacity. No admission creates a reusable pass.
type MCPGrantStatus struct {
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=64
	// +kubebuilder:validation:XValidation:rule="self >= oldSelf",message="spent capacity cannot decrease"
	Spent int32 `json:"spent"`
	// +kubebuilder:validation:XValidation:rule="!oldSelf || self",message="revocation is irreversible"
	Revoked bool `json:"revoked"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status

// MCPGrant is an expiring, finite admission ledger entry. Deleting a usable
// grant can restore capacity if re-registered, so only the expired-entry
// collector and recovery operators may delete entries.
// +kubebuilder:validation:XValidation:rule="!has(oldSelf.status) || has(self.status)",message="status cannot be removed"
// +kubebuilder:validation:XValidation:rule="!has(self.status) || self.status.spent <= self.spec.limit",message="spent cannot exceed the registered limit"
type MCPGrant struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is a standard object metadata
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// spec defines the desired state of MCPGrant
	// +required
	Spec MCPGrantSpec `json:"spec"`

	// status defines the observed state of MCPGrant
	// +optional
	Status *MCPGrantStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// MCPGrantList contains a list of MCPGrant
type MCPGrantList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []MCPGrant `json:"items"`
}

func init() {
	SchemeBuilder.Register(&MCPGrant{}, &MCPGrantList{})
}
