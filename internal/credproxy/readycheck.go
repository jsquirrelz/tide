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

package credproxy

import (
	"net"
	"time"
)

// CheckReady reports whether a TCP listener is bound and accepting
// connections at addr. It is the fail-closed readiness check the credproxy
// binary's -check-ready mode invokes (in turn wired into the sidecar's
// StartupProbe/ReadinessProbe as an ExecAction — see
// internal/dispatch/podjob/jobspec.go).
//
// A successful TCP dial proves the listener is bound, closing exactly the
// ECONNREFUSED startup race this check exists to detect; no TLS handshake is
// required. Any dial error (including timeout) is returned unchanged —
// fail-closed, never a silent nil on failure.
func CheckReady(addr string, timeout time.Duration) error {
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return err
	}
	return conn.Close()
}
