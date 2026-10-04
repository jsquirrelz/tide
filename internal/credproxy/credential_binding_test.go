package credproxy

import (
	"strings"
	"testing"
)

func TestCredentialBinding(t *testing.T) {
	key := []byte(strings.Repeat("k", 32))
	providers := map[string]string{"/anthropic": "fixture-a", "/openai": "fixture-b"}
	binding, err := SignCredentialBinding(key, "stage", "attempt", providers, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"same", "reordered", "rotated provider", "rotated signing", "different attempt", "different owner", "added provider", "missing binding", "partial legacy", "legacy", "changed endpoint"} {
		t.Run(scenario, func(t *testing.T) {
			actual := map[string]string{"/openai": "fixture-b", "/anthropic": "fixture-a"}
			owner, attempt, expected := "stage", "attempt", binding
			actualKey := key
			endpoint := ""
			switch scenario {
			case "changed endpoint":
				endpoint = "changed"
			case "rotated provider":
				actual["/anthropic"] = "changed"
			case "rotated signing":
				actualKey = []byte(strings.Repeat("x", 32))
			case "different attempt":
				attempt = "another"
			case "different owner":
				owner = "another"
			case "added provider":
				actual["/other"] = "extra"
			case "missing binding":
				expected = ""
			case "partial legacy":
				attempt = ""
			case "legacy":
				attempt = ""
				expected = ""
			}
			err := VerifyCredentialBinding(actualKey, owner, attempt, expected, actual, endpoint)
			wantError := scenario != "same" && scenario != "reordered" && scenario != "legacy"
			if (err != nil) != wantError {
				t.Fatalf("binding validation error=%v", err)
			}
		})
	}
}
