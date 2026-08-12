// Synthetic internal/subagent/<vendor> fixture for the analysistest "allowed"
// case. Any harness-adapter site under internal/subagent/... is explicitly
// out-of-scope for the providerfirewall analyzer by construction — that is
// where a concrete Subagent implementation's own LLM SDK usage lives (the
// real anthropic-CLI adapter that originally proved this out was removed in
// Phase 63 D-02; this fixture keeps the exemption itself under test for any
// future concrete implementation). The same LLM SDK import that triggers a
// diagnostic in violation/pkg/controller must NOT trigger one here — proving
// the firewall is precisely scoped.
package exampleprovider

import (
	_ "github.com/anthropics/anthropic-sdk-go" // no want directive — analyzer must be silent
)
