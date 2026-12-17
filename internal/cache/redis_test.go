package cache

import (
	"strings"
	"testing"
)

func TestQueueSpanAttributesDoNotIncludePayload(t *testing.T) {
	payload := `{"discord":"123","token":"super-secret-token"}`

	for _, attr := range queueSpanAttributes("dbot:new_discord_user", payload) {
		if strings.Contains(attr.Value.String(), "super-secret-token") {
			t.Fatalf("queue span attribute %q leaks the payload: %q", attr.Key, attr.Value.String())
		}
	}
}
