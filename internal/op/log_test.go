package op

import (
	"context"
	"testing"

	"github.com/bestruirui/octopus/internal/model"
)

func TestRelayLogAddKeepsOriginalID(t *testing.T) {
	relayLogCacheLock.Lock()
	originalCache := relayLogCache
	relayLogCache = make([]model.RelayLog, 0, relayLogMaxSize)
	relayLogCacheLock.Unlock()

	t.Cleanup(func() {
		relayLogCacheLock.Lock()
		relayLogCache = originalCache
		relayLogCacheLock.Unlock()
	})

	originalKeepEnabled, hasKeepEnabled := settingCache.Get(model.SettingKeyRelayLogKeepEnabled)
	settingCache.Set(model.SettingKeyRelayLogKeepEnabled, "false")
	t.Cleanup(func() {
		if hasKeepEnabled {
			settingCache.Set(model.SettingKeyRelayLogKeepEnabled, originalKeepEnabled)
			return
		}
		settingCache.Del(model.SettingKeyRelayLogKeepEnabled)
	})

	input := model.RelayLog{
		ID:               123456789,
		Time:             1710000000,
		RequestModelName: "gpt-test",
		Status:           model.RelayStatusSuccess,
	}

	if err := RelayLogAdd(context.Background(), input); err != nil {
		t.Fatalf("RelayLogAdd returned error: %v", err)
	}

	relayLogCacheLock.Lock()
	defer relayLogCacheLock.Unlock()

	if len(relayLogCache) != 1 {
		t.Fatalf("expected 1 cached log, got %d", len(relayLogCache))
	}

	if relayLogCache[0].ID != input.ID {
		t.Fatalf("expected log ID %d, got %d", input.ID, relayLogCache[0].ID)
	}
}
