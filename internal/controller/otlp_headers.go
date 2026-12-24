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

package controller

// OTLPHeadersSecretName is the fixed name of the per-project-namespace Secret
// whose OTEL_EXPORTER_OTLP_HEADERS key dispatch Jobs reference through an
// Optional secretKeyRef. Operators mirror the tide-system tide-otlp-headers
// Secret into each Project namespace under this same name, the fixed-name
// cross-namespace convention tide-signing-key also follows (docs/INSTALL.md
// § Enable tracing).
const OTLPHeadersSecretName = "tide-otlp-headers"
