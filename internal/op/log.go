package op

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"

	"github.com/bestruirui/octopus/internal/db"
	"github.com/bestruirui/octopus/internal/model"
	"github.com/bestruirui/octopus/internal/utils/log"
	"github.com/bestruirui/octopus/internal/utils/snowflake"
)

const relayLogMaxSize = 20
const relayLogMaxSizeNoDB = 100 // 当不保存到数据库时，允许更大的缓存用于实时查询
const maxActiveRelayLogs = 100  // 最大活跃请求数量

var relayLogCache = make([]model.RelayLog, 0, relayLogMaxSize)
var relayLogCacheLock sync.Mutex

var relayLogFlushLock sync.Mutex

var relayLogSubscribers = make(map[chan model.RelayLog]struct{})
var relayLogSubscribersLock sync.RWMutex

var relayLogStreamTokens = make(map[string]struct{})
var relayLogStreamTokensLock sync.RWMutex

// 活跃请求跟踪（内存中，不持久化）
var activeRelayLogs = make(map[int64]model.RelayLog)
var activeRelayLogsLock sync.RWMutex
var activeRelayLogSubscribers = make(map[chan model.RelayLog]struct{})
var activeRelayLogSubscribersLock sync.RWMutex

func RelayLogStreamTokenCreate() (string, error) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	token := hex.EncodeToString(bytes)

	relayLogStreamTokensLock.Lock()
	relayLogStreamTokens[token] = struct{}{}
	relayLogStreamTokensLock.Unlock()

	return token, nil
}

func RelayLogStreamTokenVerify(token string) bool {
	relayLogStreamTokensLock.RLock()
	_, ok := relayLogStreamTokens[token]
	relayLogStreamTokensLock.RUnlock()
	return ok
}

func RelayLogStreamTokenRevoke(token string) {
	relayLogStreamTokensLock.Lock()
	delete(relayLogStreamTokens, token)
	relayLogStreamTokensLock.Unlock()
}

func RelayLogSubscribe() chan model.RelayLog {
	ch := make(chan model.RelayLog, 10)
	relayLogSubscribersLock.Lock()
	relayLogSubscribers[ch] = struct{}{}
	relayLogSubscribersLock.Unlock()
	return ch
}

func RelayLogUnsubscribe(ch chan model.RelayLog) {
	relayLogSubscribersLock.Lock()
	delete(relayLogSubscribers, ch)
	relayLogSubscribersLock.Unlock()
	close(ch)
}

func notifySubscribers(relayLog model.RelayLog) {
	relayLogSubscribersLock.RLock()
	defer relayLogSubscribersLock.RUnlock()

	for ch := range relayLogSubscribers {
		select {
		case ch <- relayLog:
		default:
		}
	}
}

// RelayLogActiveSubscribe 订阅活跃请求更新
func RelayLogActiveSubscribe() chan model.RelayLog {
	ch := make(chan model.RelayLog, 10)
	activeRelayLogSubscribersLock.Lock()
	activeRelayLogSubscribers[ch] = struct{}{}
	activeRelayLogSubscribersLock.Unlock()

	// 发送当前所有活跃请求
	activeRelayLogsLock.RLock()
	for _, log := range activeRelayLogs {
		select {
		case ch <- log:
		default:
		}
	}
	activeRelayLogsLock.RUnlock()

	return ch
}

// RelayLogActiveUnsubscribe 取消订阅活跃请求
func RelayLogActiveUnsubscribe(ch chan model.RelayLog) {
	activeRelayLogSubscribersLock.Lock()
	delete(activeRelayLogSubscribers, ch)
	activeRelayLogSubscribersLock.Unlock()
	close(ch)
}

// notifyActiveSubscribers 通知活跃请求订阅者
func notifyActiveSubscribers(relayLog model.RelayLog) {
	activeRelayLogSubscribersLock.RLock()
	defer activeRelayLogSubscribersLock.RUnlock()

	for ch := range activeRelayLogSubscribers {
		select {
		case ch <- relayLog:
		default:
		}
	}
}

// RelayLogActiveCreate 创建活跃请求记录
func RelayLogActiveCreate(relayLog model.RelayLog) {
	relayLog.Status = model.RelayStatusPending

	activeRelayLogsLock.Lock()
	// 清理最旧的活跃请求（如果超过限制）
	if len(activeRelayLogs) >= maxActiveRelayLogs {
		var oldestID int64
		var oldestTime int64 = 1<<63 - 1
		for id, log := range activeRelayLogs {
			if log.Time < oldestTime {
				oldestTime = log.Time
				oldestID = id
			}
		}
		delete(activeRelayLogs, oldestID)
	}
	activeRelayLogs[relayLog.ID] = relayLog
	activeRelayLogsLock.Unlock()

	notifyActiveSubscribers(relayLog)
}

// RelayLogActiveUpdate 更新活跃请求状态
func RelayLogActiveUpdate(id int64, updates func(*model.RelayLog)) {
	activeRelayLogsLock.Lock()
	log, exists := activeRelayLogs[id]
	if !exists {
		activeRelayLogsLock.Unlock()
		return
	}
	updates(&log)
	activeRelayLogs[id] = log
	activeRelayLogsLock.Unlock()

	notifyActiveSubscribers(log)
}

// RelayLogActiveSetRunning 设置活跃请求为运行中状态
func RelayLogActiveSetRunning(id int64, channelName string, channelID int, actualModel string) {
	RelayLogActiveUpdate(id, func(log *model.RelayLog) {
		log.Status = model.RelayStatusRunning
		log.ChannelName = channelName
		log.ChannelId = channelID
		log.ActualModelName = actualModel
	})
}

// RelayLogActiveUpdateTokens 更新活跃请求的 token 数
func RelayLogActiveUpdateTokens(id int64, inputTokens, outputTokens int) {
	RelayLogActiveUpdate(id, func(log *model.RelayLog) {
		log.InputTokens = inputTokens
		log.OutputTokens = outputTokens
	})
}

// RelayLogActiveUpdateFtut 更新活跃请求的首字时间
func RelayLogActiveUpdateFtut(id int64, ftut int) {
	RelayLogActiveUpdate(id, func(log *model.RelayLog) {
		log.Ftut = ftut
	})
}

// RelayLogActiveRemove 移除活跃请求并设置最终状态
func RelayLogActiveRemove(id int64, status model.RelayStatus) {
	activeRelayLogsLock.Lock()
	log, exists := activeRelayLogs[id]
	if exists {
		// 设置最终状态
		log.Status = status
		delete(activeRelayLogs, id)
	}
	activeRelayLogsLock.Unlock()

	if exists {
		// 通知订阅者该请求已完成（带最终状态）
		notifyActiveSubscribers(log)
	}
}

// RelayLogActiveList 获取当前活跃请求列表
func RelayLogActiveList() []model.RelayLog {
	activeRelayLogsLock.RLock()
	result := make([]model.RelayLog, 0, len(activeRelayLogs))
	for _, log := range activeRelayLogs {
		result = append(result, log)
	}
	activeRelayLogsLock.RUnlock()

	// 按时间倒序排列
	for i, j := 0, len(result)-1; i < j; i, j = i+1, j-1 {
		result[i], result[j] = result[j], result[i]
	}
	return result
}

func relayLogFlushToDB(ctx context.Context) error {
	relayLogFlushLock.Lock()
	defer relayLogFlushLock.Unlock()

	relayLogCacheLock.Lock()
	if len(relayLogCache) == 0 {
		relayLogCacheLock.Unlock()
		return nil
	}
	batch := make([]model.RelayLog, len(relayLogCache))
	copy(batch, relayLogCache)
	flushedUpto := len(batch)
	relayLogCacheLock.Unlock()

	result := db.GetDB().WithContext(ctx).Create(&batch)
	if result.Error != nil {
		return result.Error
	}

	relayLogCacheLock.Lock()
	if len(relayLogCache) >= flushedUpto {
		relayLogCache = relayLogCache[flushedUpto:]
	} else {
		relayLogCache = relayLogCache[:0]
	}
	if len(relayLogCache) == 0 {
		relayLogCache = make([]model.RelayLog, 0, relayLogMaxSize)
	}
	relayLogCacheLock.Unlock()

	return nil
}

func RelayLogAdd(ctx context.Context, relayLog model.RelayLog) error {
	enabled, err := SettingGetBool(model.SettingKeyRelayLogKeepEnabled)
	if err != nil {
		return err
	}
	maxSize := relayLogMaxSize
	if !enabled {
		maxSize = relayLogMaxSizeNoDB
	}
	relayLog.ID = snowflake.GenerateID()
	go notifySubscribers(relayLog)

	relayLogCacheLock.Lock()
	relayLogCache = append(relayLogCache, relayLog)
	if len(relayLogCache) >= maxSize {
		if enabled {
			relayLogCacheLock.Unlock()
			return relayLogFlushToDB(ctx)
		}
		// 如果未启用日志保存，移除最旧的日志，保留最新的日志用于实时查询
		keepSize := maxSize / 2
		if len(relayLogCache) > keepSize {
			relayLogCache = relayLogCache[len(relayLogCache)-keepSize:]
		}
	}
	relayLogCacheLock.Unlock()
	return nil
}

func RelayLogSaveDBTask(ctx context.Context) error {
	log.Debugf("relay log save db task started")
	startTime := time.Now()
	defer func() {
		log.Debugf("relay log save db task finished, save time: %s", time.Since(startTime))
	}()
	enabled, err := SettingGetBool(model.SettingKeyRelayLogKeepEnabled)
	if err != nil {
		return err
	}

	if enabled {
		if err := relayLogFlushToDB(ctx); err != nil {
			return err
		}
		return relayLogCleanup(ctx)
	}

	// 如果未启用日志保存，检查缓存大小，如果超过限制则清理旧日志
	relayLogCacheLock.Lock()
	if len(relayLogCache) > relayLogMaxSizeNoDB {
		keepSize := relayLogMaxSizeNoDB / 2
		relayLogCache = relayLogCache[len(relayLogCache)-keepSize:]
	}
	relayLogCacheLock.Unlock()

	return nil
}

func relayLogCleanup(ctx context.Context) error {
	keepPeriod, err := SettingGetInt(model.SettingKeyRelayLogKeepPeriod)
	if err != nil {
		return err
	}

	if keepPeriod <= 0 {
		return nil
	}

	cutoffTime := time.Now().Add(-time.Duration(keepPeriod) * 24 * time.Hour).Unix()
	return db.GetDB().WithContext(ctx).Where("time < ?", cutoffTime).Delete(&model.RelayLog{}).Error
}

// RelayLogList 查询日志列表，支持可选的时间范围过滤
// startTime 和 endTime 为 nil 时表示不限制时间范围
func RelayLogList(ctx context.Context, startTime, endTime *int, page, pageSize int) ([]model.RelayLog, error) {
	enabled, err := SettingGetBool(model.SettingKeyRelayLogKeepEnabled)
	if err != nil {
		return nil, err
	}
	hasTimeFilter := startTime != nil && endTime != nil

	// 获取缓存中符合条件的日志
	relayLogCacheLock.Lock()
	var cachedLogs []model.RelayLog
	for _, log := range relayLogCache {
		if hasTimeFilter {
			if log.Time >= int64(*startTime) && log.Time <= int64(*endTime) {
				cachedLogs = append(cachedLogs, log)
			}
		} else {
			cachedLogs = append(cachedLogs, log)
		}
	}
	relayLogCacheLock.Unlock()

	// 反转缓存日志顺序（原本新的在末尾，反转后新的在前面，方便分页）
	for i, j := 0, len(cachedLogs)-1; i < j; i, j = i+1, j-1 {
		cachedLogs[i], cachedLogs[j] = cachedLogs[j], cachedLogs[i]
	}

	cacheCount := len(cachedLogs)
	offset := (page - 1) * pageSize

	var result []model.RelayLog

	// 先从缓存中取（缓存是最新的日志）
	if offset < cacheCount {
		cacheEnd := offset + pageSize
		if cacheEnd > cacheCount {
			cacheEnd = cacheCount
		}
		result = append(result, cachedLogs[offset:cacheEnd]...)
	}

	// 如果启用了日志保存，缓存不够时从数据库补充
	if enabled {
		remaining := pageSize - len(result)
		if remaining > 0 {
			dbOffset := 0
			if offset > cacheCount {
				dbOffset = offset - cacheCount
			}

			query := db.GetDB().WithContext(ctx)
			if hasTimeFilter {
				query = query.Where("time >= ? AND time <= ?", *startTime, *endTime)
			}

			var dbLogs []model.RelayLog
			if err := query.Order("id DESC").Offset(dbOffset).Limit(remaining).Find(&dbLogs).Error; err != nil {
				return nil, err
			}
			result = append(result, dbLogs...)
		}
	}

	return result, nil
}

func RelayLogClear(ctx context.Context) error {
	relayLogCacheLock.Lock()
	relayLogCache = make([]model.RelayLog, 0, relayLogMaxSize)
	relayLogCacheLock.Unlock()
	return db.GetDB().WithContext(ctx).Where("1 = 1").Delete(&model.RelayLog{}).Error
}
