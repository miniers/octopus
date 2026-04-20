package op

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/bestruirui/octopus/internal/db"
	"github.com/bestruirui/octopus/internal/model"
	"github.com/bestruirui/octopus/internal/utils/cache"
	"gorm.io/gorm/clause"
)

var groupCache = cache.New[int, model.Group](16)
var groupMap = cache.New[string, model.Group](16)

var (
	ErrGroupNotFound     = errors.New("group not found")
	ErrGroupItemNotFound = errors.New("group item not found")
)

type GroupItemLatestResult struct {
	Status     model.GroupItemResultStatus
	Error      string
	Delay      int
	Source     model.GroupItemResultSource
	ObservedAt int64
}

func normalizeRetryCount(v int) int {
	if v < 0 {
		return 0
	}
	return v
}

func normalizeRetryInterval(v int) int {
	if v < 0 {
		return 0
	}
	return v
}

func trimLatestError(msg string) string {
	msg = strings.TrimSpace(msg)
	if len(msg) <= 4096 {
		return msg
	}
	return strings.TrimSpace(msg[:4096]) + "\n...(truncated)"
}

func GroupList(ctx context.Context) ([]model.Group, error) {
	groups := make([]model.Group, 0, groupCache.Len())
	for _, group := range groupCache.GetAll() {
		groups = append(groups, group)
	}
	return groups, nil
}

func GroupListModel(ctx context.Context) ([]string, error) {
	models := []string{}
	for _, group := range groupCache.GetAll() {
		models = append(models, group.Name)
	}
	return models, nil
}

func GroupGet(id int, ctx context.Context) (*model.Group, error) {
	group, ok := groupCache.Get(id)
	if !ok {
		return nil, ErrGroupNotFound
	}
	return &group, nil
}

func GroupGetMap(name string, ctx context.Context) (model.Group, error) {
	items, ok := groupMap.Get(name)
	if !ok {
		return model.Group{}, ErrGroupNotFound
	}
	return items, nil
}

func GroupCreate(group *model.Group, ctx context.Context) error {
	for i := range group.Items {
		group.Items[i].RetryCount = normalizeRetryCount(group.Items[i].RetryCount)
		group.Items[i].RetryInterval = normalizeRetryInterval(group.Items[i].RetryInterval)
	}
	if err := db.GetDB().WithContext(ctx).Create(group).Error; err != nil {
		return err
	}
	groupCache.Set(group.ID, *group)
	groupMap.Set(group.Name, *group)
	return nil
}

func GroupUpdate(req *model.GroupUpdateRequest, ctx context.Context) (*model.Group, error) {
	oldGroup, ok := groupCache.Get(req.ID)
	if !ok {
		return nil, ErrGroupNotFound
	}
	oldName := oldGroup.Name

	tx := db.GetDB().WithContext(ctx).Begin()
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	var selectFields []string
	updates := model.Group{ID: req.ID}

	if req.Name != nil {
		selectFields = append(selectFields, "name")
		updates.Name = *req.Name
	}
	if req.Mode != nil {
		selectFields = append(selectFields, "mode")
		updates.Mode = *req.Mode
	}
	if req.MatchRegex != nil {
		selectFields = append(selectFields, "match_regex")
		updates.MatchRegex = *req.MatchRegex
	}
	if req.FirstTokenTimeOut != nil {
		selectFields = append(selectFields, "first_token_time_out")
		updates.FirstTokenTimeOut = *req.FirstTokenTimeOut
	}
	if req.SessionKeepTime != nil {
		selectFields = append(selectFields, "session_keep_time")
		updates.SessionKeepTime = *req.SessionKeepTime
	}

	if len(selectFields) > 0 {
		if err := tx.Model(&model.Group{}).Where("id = ?", req.ID).Select(selectFields).Updates(&updates).Error; err != nil {
			tx.Rollback()
			return nil, fmt.Errorf("failed to update group: %w", err)
		}
	}

	if len(req.ItemsToDelete) > 0 {
		if err := tx.Where("id IN ? AND group_id = ?", req.ItemsToDelete, req.ID).Delete(&model.GroupItem{}).Error; err != nil {
			tx.Rollback()
			return nil, fmt.Errorf("failed to delete items: %w", err)
		}
	}

	if len(req.ItemsToUpdate) > 0 {
		for _, item := range req.ItemsToUpdate {
			updatesMap := map[string]interface{}{
				"priority":       item.Priority,
				"weight":         item.Weight,
				"retry_count":    normalizeRetryCount(item.RetryCount),
				"retry_interval": normalizeRetryInterval(item.RetryInterval),
			}
			if err := tx.Model(&model.GroupItem{}).
				Where("id = ? AND group_id = ?", item.ID, req.ID).
				Updates(updatesMap).Error; err != nil {
				tx.Rollback()
				return nil, fmt.Errorf("failed to update items: %w", err)
			}
		}
	}

	if len(req.ItemsToAdd) > 0 {
		newItems := make([]model.GroupItem, len(req.ItemsToAdd))
		for i, item := range req.ItemsToAdd {
			newItems[i] = model.GroupItem{
				GroupID:       req.ID,
				ChannelID:     item.ChannelID,
				ModelName:     item.ModelName,
				Priority:      item.Priority,
				Weight:        item.Weight,
				RetryCount:    normalizeRetryCount(item.RetryCount),
				RetryInterval: normalizeRetryInterval(item.RetryInterval),
			}
		}
		if err := tx.Create(&newItems).Error; err != nil {
			tx.Rollback()
			return nil, fmt.Errorf("failed to create items: %w", err)
		}
	}

	if err := tx.Commit().Error; err != nil {
		return nil, fmt.Errorf("failed to commit transaction: %w", err)
	}

	if err := groupRefreshCacheByID(req.ID, ctx); err != nil {
		return nil, err
	}

	group, _ := groupCache.Get(req.ID)
	if oldName != "" && oldName != group.Name {
		groupMap.Del(oldName)
	}
	return &group, nil
}

func GroupDel(id int, ctx context.Context) error {
	group, ok := groupCache.Get(id)
	if !ok {
		return ErrGroupNotFound
	}

	tx := db.GetDB().WithContext(ctx).Begin()
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
		}
	}()

	if err := tx.Where("group_id = ?", id).Delete(&model.GroupItem{}).Error; err != nil {
		tx.Rollback()
		return fmt.Errorf("failed to delete group items: %w", err)
	}

	if err := tx.Delete(&model.Group{}, id).Error; err != nil {
		tx.Rollback()
		return fmt.Errorf("failed to delete group: %w", err)
	}

	if err := tx.Commit().Error; err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}

	groupCache.Del(id)
	groupMap.Del(group.Name)
	return nil
}

func GroupItemAdd(item *model.GroupItem, ctx context.Context) error {
	if _, ok := groupCache.Get(item.GroupID); !ok {
		return ErrGroupNotFound
	}

	item.RetryCount = normalizeRetryCount(item.RetryCount)
	item.RetryInterval = normalizeRetryInterval(item.RetryInterval)
	if err := db.GetDB().WithContext(ctx).Create(item).Error; err != nil {
		return err
	}

	return groupRefreshCacheByID(item.GroupID, ctx)
}

func GroupItemBatchAdd(groupID int, items []model.GroupIDAndLLMName, ctx context.Context) error {
	if len(items) == 0 {
		return nil
	}

	group, ok := groupCache.Get(groupID)
	if !ok {
		return ErrGroupNotFound
	}

	seen := make(map[string]struct{}, len(items))
	uniq := make([]model.GroupIDAndLLMName, 0, len(items))
	for _, it := range items {
		if it.ChannelID == 0 || it.ModelName == "" {
			continue
		}
		k := fmt.Sprintf("%d|%s", it.ChannelID, it.ModelName)
		if _, exists := seen[k]; exists {
			continue
		}
		seen[k] = struct{}{}
		uniq = append(uniq, it)
	}
	if len(uniq) == 0 {
		return nil
	}

	nextPriority := 1
	for _, gi := range group.Items {
		if gi.Priority >= nextPriority {
			nextPriority = gi.Priority + 1
		}
	}

	newItems := make([]model.GroupItem, 0, len(uniq))
	for _, it := range uniq {
		newItems = append(newItems, model.GroupItem{
			GroupID:       groupID,
			ChannelID:     it.ChannelID,
			ModelName:     it.ModelName,
			Priority:      nextPriority,
			Weight:        1,
			RetryCount:    0,
			RetryInterval: 0,
		})
		nextPriority++
	}

	if err := db.GetDB().WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "group_id"}, {Name: "channel_id"}, {Name: "model_name"}},
			DoNothing: true,
		}).
		Create(&newItems).Error; err != nil {
		return fmt.Errorf("failed to create group items: %w", err)
	}

	return groupRefreshCacheByID(groupID, ctx)
}

func GroupItemUpdate(item *model.GroupItem, ctx context.Context) error {
	item.RetryCount = normalizeRetryCount(item.RetryCount)
	item.RetryInterval = normalizeRetryInterval(item.RetryInterval)
	if err := db.GetDB().WithContext(ctx).Model(item).
		Select("ModelName", "Priority", "Weight", "RetryCount", "RetryInterval").
		Updates(item).Error; err != nil {
		return err
	}

	return groupRefreshCacheByID(item.GroupID, ctx)
}

func GroupItemDel(id int, ctx context.Context) error {
	var item model.GroupItem
	if err := db.GetDB().WithContext(ctx).First(&item, id).Error; err != nil {
		return ErrGroupItemNotFound
	}

	if err := db.GetDB().WithContext(ctx).Delete(&item).Error; err != nil {
		return err
	}

	return groupRefreshCacheByID(item.GroupID, ctx)
}

func GroupItemGet(id int, ctx context.Context) (*model.GroupItem, error) {
	var item model.GroupItem
	if err := db.GetDB().WithContext(ctx).First(&item, id).Error; err != nil {
		return nil, ErrGroupItemNotFound
	}
	return &item, nil
}

func GroupItemUpdateLatestResult(itemID int, result GroupItemLatestResult, ctx context.Context) error {
	item, err := GroupItemGet(itemID, ctx)
	if err != nil {
		return err
	}
	updates := map[string]interface{}{
		"latest_status":      result.Status,
		"latest_error":       trimLatestError(result.Error),
		"latest_delay":       result.Delay,
		"latest_source":      result.Source,
		"latest_observed_at": result.ObservedAt,
	}
	if err := db.GetDB().WithContext(ctx).
		Model(&model.GroupItem{}).
		Where("id = ?", itemID).
		Updates(updates).Error; err != nil {
		return fmt.Errorf("failed to update group item result: %w", err)
	}
	return groupRefreshCacheByID(item.GroupID, ctx)
}

func GroupItemUpdateLatestResultByGroupAndModel(groupID, channelID int, modelName string, result GroupItemLatestResult, ctx context.Context) error {
	updates := map[string]interface{}{
		"latest_status":      result.Status,
		"latest_error":       trimLatestError(result.Error),
		"latest_delay":       result.Delay,
		"latest_source":      result.Source,
		"latest_observed_at": result.ObservedAt,
	}
	if err := db.GetDB().WithContext(ctx).
		Model(&model.GroupItem{}).
		Where("group_id = ? AND channel_id = ? AND model_name = ?", groupID, channelID, modelName).
		Updates(updates).Error; err != nil {
		return fmt.Errorf("failed to update group item result: %w", err)
	}
	return groupRefreshCacheByID(groupID, ctx)
}

// GroupItemBatchDelByChannelAndModels 根据渠道ID和模型名称批量删除分组项
func GroupItemBatchDelByChannelAndModels(keys []model.GroupIDAndLLMName, ctx context.Context) error {
	if len(keys) == 0 {
		return nil
	}

	conditions := make([][]interface{}, len(keys))
	for i, key := range keys {
		conditions[i] = []interface{}{key.ChannelID, key.ModelName}
	}

	var groupIDs []int
	if err := db.GetDB().WithContext(ctx).
		Model(&model.GroupItem{}).
		Distinct("group_id").
		Where("(channel_id, model_name) IN ?", conditions).
		Pluck("group_id", &groupIDs).Error; err != nil {
		return fmt.Errorf("failed to find group ids: %w", err)
	}

	if len(groupIDs) == 0 {
		return nil
	}

	if err := db.GetDB().WithContext(ctx).
		Where("(channel_id, model_name) IN ?", conditions).
		Delete(&model.GroupItem{}).Error; err != nil {
		return fmt.Errorf("failed to delete group items: %w", err)
	}

	if err := groupRefreshCacheByIDs(groupIDs, ctx); err != nil {
		return fmt.Errorf("failed to refresh group cache: %w", err)
	}

	return nil
}

func GroupItemList(groupID int, ctx context.Context) ([]model.GroupItem, error) {
	var items []model.GroupItem
	if err := db.GetDB().WithContext(ctx).
		Where("group_id = ?", groupID).
		Order("priority ASC").
		Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

func GroupItemsTouchRelayResult(groupID int, attempts []model.ChannelAttempt, success bool, finalErr error, observedAt time.Time, ctx context.Context) error {
	if groupID == 0 || len(attempts) == 0 {
		return nil
	}

	for _, attempt := range attempts {
		if attempt.ChannelID == 0 || attempt.ModelName == "" {
			continue
		}
		status := model.GroupItemResultStatusFailed
		if attempt.Status == model.AttemptSuccess {
			status = model.GroupItemResultStatusSuccess
		} else if attempt.Status != model.AttemptFailed {
			continue
		}
		errMsg := attempt.Msg
		if success && attempt.Status == model.AttemptSuccess {
			errMsg = ""
		}
		if !success && finalErr != nil && attempt.Status == model.AttemptFailed && errMsg == "" {
			errMsg = finalErr.Error()
		}
		if err := GroupItemUpdateLatestResultByGroupAndModel(groupID, attempt.ChannelID, attempt.ModelName, GroupItemLatestResult{
			Status:     status,
			Error:      errMsg,
			Delay:      attempt.Duration,
			Source:     model.GroupItemResultSourceRelay,
			ObservedAt: observedAt.Unix(),
		}, ctx); err != nil {
			return err
		}
	}
	return nil
}

func groupRefreshCache(ctx context.Context) error {
	groups := []model.Group{}
	if err := db.GetDB().WithContext(ctx).
		Preload("Items").
		Find(&groups).Error; err != nil {
		return err
	}
	for _, group := range groups {
		groupCache.Set(group.ID, group)
		groupMap.Set(group.Name, group)
	}
	return nil
}

func groupRefreshCacheByID(id int, ctx context.Context) error {
	var group model.Group
	if err := db.GetDB().WithContext(ctx).
		Preload("Items").
		First(&group, id).Error; err != nil {
		return err
	}
	groupCache.Set(group.ID, group)
	groupMap.Set(group.Name, group)
	return nil
}

func groupRefreshCacheByIDs(ids []int, ctx context.Context) error {
	if len(ids) == 0 {
		return nil
	}
	var groups []model.Group
	if err := db.GetDB().WithContext(ctx).
		Preload("Items").
		Where("id IN ?", ids).
		Find(&groups).Error; err != nil {
		return err
	}
	for _, group := range groups {
		groupCache.Set(group.ID, group)
		groupMap.Set(group.Name, group)
	}
	return nil
}
