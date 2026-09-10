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
	"testing"
	"time"
)

// TestCheckReady_ListenerBound_ReturnsNil pins the happy path of the fail-closed
// readiness check the -check-ready exec probe invokes: a bound TCP listener at
// addr must produce a nil error.
func TestCheckReady_ListenerBound_ReturnsNil(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to open test listener: %v", err)
	}
	defer ln.Close() //nolint:errcheck

	if err := CheckReady(ln.Addr().String(), time.Second); err != nil {
		t.Errorf("CheckReady(%q) = %v; want nil", ln.Addr().String(), err)
	}
}

// TestCheckReady_NothingListening_ReturnsError pins the fail-closed contract:
// nothing bound at addr must produce a non-nil error, never a silent nil that
// would let a StartupProbe/ReadinessProbe pass against a dead listener.
func TestCheckReady_NothingListening_ReturnsError(t *testing.T) {
	// Bind a listener, read its address, then close it — the address is very
	// likely to still refuse connections (kernel does not immediately hand out
	// the exact same ephemeral port in the same test process), which is the
	// standard "unbound loopback port" case CheckReady must fail closed on.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to open throwaway listener: %v", err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatalf("failed to close throwaway listener: %v", err)
	}

	if err := CheckReady(addr, time.Second); err == nil {
		t.Errorf("CheckReady(%q) = nil; want a non-nil fail-closed error against an unbound port", addr)
	}
}
