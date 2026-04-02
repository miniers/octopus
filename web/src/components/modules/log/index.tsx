'use client';

import { useCallback, useMemo } from 'react';
import { useLogs } from '@/api/endpoints/log';
import { LogCard, ActiveLogCard } from './Item';
import { Loader2 } from 'lucide-react';
import { useTranslations } from 'next-intl';
import { VirtualizedGrid } from '@/components/common/VirtualizedGrid';

/**
 * 日志页面组件
 * - 初始加载 pageSize 条历史日志
 * - SSE 实时推送新日志和活跃请求
 * - 活跃请求显示在最上方，带实时状态更新
 * - 滚动自动加载更多
 */
export function Log() {
    const t = useTranslations('log');
    const { logs, activeLogs, hasMore, isLoading, isLoadingMore, loadMore } = useLogs({ pageSize: 10 });

    // 合并活跃请求和历史日志
    const allLogs = useMemo(() => {
        return [...activeLogs, ...logs];
    }, [activeLogs, logs]);

    const canLoadMore = hasMore && !isLoading && !isLoadingMore && logs.length > 0;
    const handleReachEnd = useCallback(() => {
        if (!canLoadMore) return;
        void loadMore();
    }, [canLoadMore, loadMore]);

    const footer = useMemo(() => {
        if (hasMore && (isLoading || isLoadingMore)) {
            return (
                <div className="flex justify-center py-4">
                    <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
                </div>
            );
        }
        if (!hasMore && logs.length > 0) {
            return (
                <div className="flex justify-center py-4">
                    <span className="text-sm text-muted-foreground">{t('list.noMore')}</span>
                </div>
            );
        }
        return null;
    }, [hasMore, isLoading, isLoadingMore, logs.length, t]);

    return (
        <VirtualizedGrid
            items={allLogs}
            layout="list"
            columns={{ default: 1 }}
            estimateItemHeight={80}
            overscan={8}
            getItemKey={(log) => `log-${log.id}-${log.status}`}
            renderItem={(log) => {
                const isActive = log.status === 'pending' || log.status === 'running';
                return isActive ? <ActiveLogCard log={log} /> : <LogCard log={log} />;
            }}
            footer={footer}
            onReachEnd={handleReachEnd}
            reachEndEnabled={canLoadMore}
            reachEndOffset={2}
        />
    );
}
