package op

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/bestruirui/octopus/internal/db"
	"github.com/bestruirui/octopus/internal/model"
	"github.com/bestruirui/octopus/internal/utils/cache"
	"github.com/bestruirui/octopus/internal/transformer/outbound"
)

func setupGroupTestDB(t *testing.T) context.Context {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "group-test.db")
	if err := db.InitDB("sqlite", dbPath, false); err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Fatalf("Close failed: %v", err)
		}
	})

	groupCache = cache.New[int, model.Group](16)
	groupMap = cache.New[string, model.Group](16)

	return context.Background()
}

func TestGroupCreateNormalizesRetryFields(t *testing.T) {
	ctx := setupGroupTestDB(t)

	group := &model.Group{
		Name: "retry-normalize",
		Mode: model.GroupModeFailover,
		Items: []model.GroupItem{{
			ChannelID:     1,
			ModelName:     "gpt-4o",
			Priority:      1,
			Weight:        1,
			RetryCount:    -3,
			RetryInterval: -200,
		}},
	}

	if err := GroupCreate(group, ctx); err != nil {
		t.Fatalf("GroupCreate failed: %v", err)
	}

	items, err := GroupItemList(group.ID, ctx)
	if err != nil {
		t.Fatalf("GroupItemList failed: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(items))
	}
	if items[0].RetryCount != 0 {
		t.Fatalf("expected retry_count=0, got %d", items[0].RetryCount)
	}
	if items[0].RetryInterval != 0 {
		t.Fatalf("expected retry_interval=0, got %d", items[0].RetryInterval)
	}
}

func TestGroupGetNotFoundUsesStableError(t *testing.T) {
	ctx := setupGroupTestDB(t)

	if _, err := GroupGet(999, ctx); !errors.Is(err, ErrGroupNotFound) {
		t.Fatalf("expected ErrGroupNotFound, got %v", err)
	}
	if _, err := GroupItemGet(999, ctx); !errors.Is(err, ErrGroupItemNotFound) {
		t.Fatalf("expected ErrGroupItemNotFound, got %v", err)
	}
}

func TestGroupItemsTouchRelayResultUpdatesLatestObservation(t *testing.T) {
	ctx := setupGroupTestDB(t)

	channel := &model.Channel{
		Name:    "test-channel",
		Type:    outbound.OutboundTypeOpenAIChat,
		Enabled: true,
		Model:   "gpt-4o",
	}
	if err := db.GetDB().WithContext(ctx).Create(channel).Error; err != nil {
		t.Fatalf("create channel failed: %v", err)
	}

	group := &model.Group{
		Name: "relay-touch",
		Mode: model.GroupModeFailover,
		Items: []model.GroupItem{{
			ChannelID: channel.ID,
			ModelName: "gpt-4o",
			Priority:  1,
			Weight:    1,
		}},
	}
	if err := GroupCreate(group, ctx); err != nil {
		t.Fatalf("GroupCreate failed: %v", err)
	}

	observedAt := time.Unix(1710001234, 0)
	attemptErr := fmt.Errorf("upstream timeout")
	attemptMsg := "attempt failed"
	if err := GroupItemsTouchRelayResult(group.ID, []model.ChannelAttempt{{
		ChannelID:   channel.ID,
		ChannelName: channel.Name,
		ModelName:   "gpt-4o",
		Status:      model.AttemptFailed,
		Duration:    321,
		Msg:         attemptMsg,
	}}, false, attemptErr, observedAt, ctx); err != nil {
		t.Fatalf("GroupItemsTouchRelayResult failed: %v", err)
	}

	items, err := GroupItemList(group.ID, ctx)
	if err != nil {
		t.Fatalf("GroupItemList failed: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(items))
	}
	item := items[0]
	if item.LatestStatus != model.GroupItemResultStatusFailed {
		t.Fatalf("expected latest_status=failed, got %s", item.LatestStatus)
	}
	if item.LatestSource != model.GroupItemResultSourceRelay {
		t.Fatalf("expected latest_source=relay, got %s", item.LatestSource)
	}
	if item.LatestDelay != 321 {
		t.Fatalf("expected latest_delay=321, got %d", item.LatestDelay)
	}
	if item.LatestObservedAt != observedAt.Unix() {
		t.Fatalf("expected latest_observed_at=%d, got %d", observedAt.Unix(), item.LatestObservedAt)
	}
	if item.LatestError != attemptMsg {
		t.Fatalf("expected latest_error=%q, got %q", attemptMsg, item.LatestError)
	}

	observedAt = observedAt.Add(time.Minute)
	if err := GroupItemsTouchRelayResult(group.ID, []model.ChannelAttempt{{
		ChannelID:   channel.ID,
		ChannelName: channel.Name,
		ModelName:   "gpt-4o",
		Status:      model.AttemptSuccess,
		Duration:    88,
		Msg:         "should be cleared",
	}}, true, nil, observedAt, ctx); err != nil {
		t.Fatalf("GroupItemsTouchRelayResult success update failed: %v", err)
	}

	items, err = GroupItemList(group.ID, ctx)
	if err != nil {
		t.Fatalf("GroupItemList after success failed: %v", err)
	}
	item = items[0]
	if item.LatestStatus != model.GroupItemResultStatusSuccess {
		t.Fatalf("expected latest_status=success, got %s", item.LatestStatus)
	}
	if item.LatestError != "" {
		t.Fatalf("expected latest_error cleared, got %q", item.LatestError)
	}
	if item.LatestDelay != 88 {
		t.Fatalf("expected latest_delay=88, got %d", item.LatestDelay)
	}
	if item.LatestObservedAt != observedAt.Unix() {
		t.Fatalf("expected latest_observed_at=%d, got %d", observedAt.Unix(), item.LatestObservedAt)
	}
}

func TestGroupItemsTouchRelayResultWithCanceledContextStillPersists(t *testing.T) {
	ctx := setupGroupTestDB(t)

	channel := &model.Channel{
		Name:    "canceled-context-channel",
		Type:    outbound.OutboundTypeOpenAIChat,
		Enabled: true,
		Model:   "gpt-4o",
	}
	if err := db.GetDB().WithContext(ctx).Create(channel).Error; err != nil {
		t.Fatalf("create channel failed: %v", err)
	}

	group := &model.Group{
		Name: "relay-canceled-context",
		Mode: model.GroupModeFailover,
		Items: []model.GroupItem{{
			ChannelID: channel.ID,
			ModelName: "gpt-4o",
			Priority:  1,
			Weight:    1,
		}},
	}
	if err := GroupCreate(group, ctx); err != nil {
		t.Fatalf("GroupCreate failed: %v", err)
	}

	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()

	observedAt := time.Unix(1710002234, 0)
	if err := GroupItemsTouchRelayResult(group.ID, []model.ChannelAttempt{{
		ChannelID:   channel.ID,
		ChannelName: channel.Name,
		ModelName:   "gpt-4o",
		Status:      model.AttemptSuccess,
		Duration:    66,
	}}, true, nil, observedAt, context.WithoutCancel(canceledCtx)); err != nil {
		t.Fatalf("GroupItemsTouchRelayResult with detached context failed: %v", err)
	}

	items, err := GroupItemList(group.ID, ctx)
	if err != nil {
		t.Fatalf("GroupItemList failed: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(items))
	}
	if items[0].LatestStatus != model.GroupItemResultStatusSuccess {
		t.Fatalf("expected latest_status=success, got %s", items[0].LatestStatus)
	}
	if items[0].LatestObservedAt != observedAt.Unix() {
		t.Fatalf("expected latest_observed_at=%d, got %d", observedAt.Unix(), items[0].LatestObservedAt)
	}
}
