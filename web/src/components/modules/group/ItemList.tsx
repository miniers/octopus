'use client';

import { useEffect, useId, useRef, useState } from 'react';
import { Layers, GripVertical, X, Trash2, Play, LoaderCircle } from 'lucide-react';
import {
    DragDropContext,
    Draggable,
    Droppable,
    type DraggableProvided,
    type DropResult,
} from '@hello-pangea/dnd';
import { motion, AnimatePresence } from 'motion/react';
import { cn } from '@/lib/utils';
import { getModelIcon } from '@/lib/model-icons';
import type { LLMChannel } from '@/api/endpoints/model';
import type { GroupItemResultSource, GroupItemResultStatus } from '@/api/endpoints/group';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/animate-ui/components/animate/tooltip';
import { useTranslations } from 'next-intl';

export interface SelectedMember extends LLMChannel {
    id: string;
    item_id?: number;
    weight?: number;
    retry_count?: number;
    retry_interval?: number;
    latest_status?: GroupItemResultStatus;
    latest_error?: string;
    latest_delay?: number;
    latest_source?: GroupItemResultSource;
    latest_observed_at?: number;
}

function reorderList<T>(list: T[], startIndex: number, endIndex: number): T[] {
    const result = [...list];
    const [removed] = result.splice(startIndex, 1);
    result.splice(endIndex, 0, removed);
    return result;
}

function formatObservedAt(timestamp?: number): string | null {
    if (!timestamp || timestamp <= 0) return null;
    return new Date(timestamp * 1000).toLocaleString();
}

type MemberItemDnd = {
    innerRef: DraggableProvided['innerRef'];
    draggableProps: DraggableProvided['draggableProps'];
    dragHandleProps: DraggableProvided['dragHandleProps'];
    isDragging: boolean;
};

function MemberItem({
    member,
    onRemove,
    onWeightChange,
    onRetryCountChange,
    onRetryIntervalChange,
    onTest,
    isTesting,
    isRemoving,
    index,
    showWeight = false,
    showRetry = false,
    showTestAction = false,
    showConfirmDelete = true,
    layoutScope,
    dnd,
}: {
    member: SelectedMember;
    onRemove: (id: string) => void;
    onWeightChange?: (id: string, weight: number) => void;
    onRetryCountChange?: (id: string, retryCount: number) => void;
    onRetryIntervalChange?: (id: string, retryInterval: number) => void;
    onTest?: (id: string) => void;
    isTesting?: boolean;
    isRemoving?: boolean;
    index: number;
    showWeight?: boolean;
    showRetry?: boolean;
    showTestAction?: boolean;
    showConfirmDelete?: boolean;
    layoutScope?: string;
    dnd: MemberItemDnd;
}) {
    const { Avatar: ModelAvatar } = getModelIcon(member.name);
    const [confirmDelete, setConfirmDelete] = useState(false);
    const isDisabled = member.enabled === false;
    const t = useTranslations('group');

    const statusTone = member.latest_status === 'success'
        ? 'bg-emerald-500/10 text-emerald-600'
        : member.latest_status === 'failed'
            ? 'bg-destructive/10 text-destructive'
            : 'bg-muted text-muted-foreground';

    const statusLabel = member.latest_status === 'success'
        ? t('card.status.success')
        : member.latest_status === 'failed'
            ? t('card.status.failed')
            : t('card.status.unknown');

    const sourceLabel = member.latest_source === 'relay'
        ? t('card.source.relay')
        : member.latest_source === 'manual_test'
            ? t('card.source.manualTest')
            : null;
    const observedAtLabel = formatObservedAt(member.latest_observed_at);

    return (
        <div
            // DnD libraries provide imperative refs/props; this access pattern is required here.
            // eslint-disable-next-line react-hooks/refs
            ref={dnd.innerRef}
            // eslint-disable-next-line react-hooks/refs
            {...dnd.draggableProps}
            className={cn('rounded-lg grid transition-[grid-template-rows] duration-200', isRemoving ? 'grid-rows-[0fr]' : 'grid-rows-[1fr]')}
            // eslint-disable-next-line react-hooks/refs
            style={{
                // eslint-disable-next-line react-hooks/refs
                ...(dnd.draggableProps?.style ?? {}),
                // eslint-disable-next-line react-hooks/refs
                ...(dnd.isDragging ? { zIndex: 50, boxShadow: '0 8px 32px rgba(0,0,0,0.15)' } : null),
            }}
        >
            <div className={cn(
                'flex items-center gap-2 rounded-lg bg-background border border-border/50 px-2.5 py-2 select-none transition-opacity duration-200 relative overflow-hidden',
                isRemoving && 'opacity-0',
                isDisabled && 'opacity-60 grayscale'
            )}>
                <span className={cn(
                    'size-5 rounded-md text-xs font-bold grid place-items-center shrink-0',
                    isDisabled ? 'bg-muted text-muted-foreground' : 'bg-primary/10 text-primary'
                )}>
                    {index + 1}
                </span>

                <div
                    className={cn(
                        'p-0.5 rounded touch-none transition-colors',
                        isDisabled
                            ? 'cursor-grab active:cursor-grabbing hover:bg-muted/60'
                            : 'cursor-grab active:cursor-grabbing hover:bg-muted'
                    )}
                    // eslint-disable-next-line react-hooks/refs
                    {...dnd.dragHandleProps}
                >
                    <GripVertical className="size-3.5 text-muted-foreground" />
                </div>

                <span className={cn(isDisabled && 'opacity-70')}>
                    <ModelAvatar size={18} />
                </span>

                <div className="flex flex-col min-w-0 flex-1 gap-1">
                    <Tooltip side="top" sideOffset={10} align="start">
                        <TooltipTrigger className={cn(
                            'text-sm font-medium truncate leading-tight text-left',
                            isDisabled && 'text-muted-foreground'
                        )}>
                            {member.name}
                        </TooltipTrigger>
                        <TooltipContent key={member.name}>{member.name}</TooltipContent>
                    </Tooltip>
                    <span className="text-[10px] text-muted-foreground truncate leading-tight">{member.channel_name}</span>
                    <div className="flex flex-wrap items-center gap-1 text-[10px]">
                        {member.latest_status === 'success' && observedAtLabel ? (
                            <Tooltip side="top" sideOffset={10} align="start">
                                <TooltipTrigger asChild>
                                    <span className={cn('inline-flex cursor-help items-center rounded-full px-2 py-0.5', statusTone)}>{statusLabel}</span>
                                </TooltipTrigger>
                                <TooltipContent>{observedAtLabel}</TooltipContent>
                            </Tooltip>
                        ) : (
                            <span className={cn('inline-flex items-center rounded-full px-2 py-0.5', statusTone)}>{statusLabel}</span>
                        )}
                        {typeof member.latest_delay === 'number' && member.latest_delay > 0 && (
                            <span className="text-muted-foreground">{member.latest_delay}ms</span>
                        )}
                        {sourceLabel && <span className="text-muted-foreground">{sourceLabel}</span>}
                        {member.latest_status === 'failed' && member.latest_error && (
                            <Tooltip side="top" sideOffset={10} align="start">
                                <TooltipTrigger asChild>
                                    <button type="button" className="text-destructive underline decoration-dotted underline-offset-2">
                                        {t('card.status.error')}
                                    </button>
                                </TooltipTrigger>
                                <TooltipContent className="max-w-sm whitespace-pre-wrap break-words">
                                    {observedAtLabel ? `${observedAtLabel}\n${member.latest_error}` : member.latest_error}
                                </TooltipContent>
                            </Tooltip>
                        )}
                    </div>
                </div>

                {showRetry && (
                    <div className="flex items-center gap-1 shrink-0">
                        <input
                            type="number"
                            min={0}
                            value={member.retry_count ?? 0}
                            onChange={(e) => onRetryCountChange?.(member.id, Math.max(0, parseInt(e.target.value) || 0))}
                            className="w-12 h-6 text-xs text-center rounded border border-border bg-muted/50 focus:outline-none focus:ring-1 focus:ring-primary"
                            title={t('form.retryCount')}
                        />
                        <input
                            type="number"
                            min={0}
                            step={100}
                            value={member.retry_interval ?? 0}
                            onChange={(e) => onRetryIntervalChange?.(member.id, Math.max(0, parseInt(e.target.value) || 0))}
                            className="w-16 h-6 text-xs text-center rounded border border-border bg-muted/50 focus:outline-none focus:ring-1 focus:ring-primary"
                            title={t('form.retryInterval')}
                        />
                    </div>
                )}

                {showWeight && (
                    <input
                        type="number"
                        min={1}
                        value={member.weight ?? 1}
                        onChange={(e) => onWeightChange?.(member.id, Math.max(1, parseInt(e.target.value) || 1))}
                        className={cn(
                            'w-12 h-6 text-xs text-center rounded border border-border bg-muted/50 focus:outline-none focus:ring-1 focus:ring-primary',
                            isDisabled && 'text-muted-foreground'
                        )}
                    />
                )}

                {showTestAction && onTest && member.item_id !== undefined && (
                    <Tooltip side="top" sideOffset={10} align="center">
                        <TooltipTrigger asChild>
                            <button
                                type="button"
                                onClick={() => onTest(member.id)}
                                disabled={!!isTesting}
                                className="p-1.5 rounded-md bg-primary/10 text-primary hover:bg-primary/20 disabled:opacity-50 shrink-0"
                            >
                                {isTesting ? <LoaderCircle className="size-3.5 animate-spin" /> : <Play className="size-3.5" />}
                            </button>
                        </TooltipTrigger>
                        <TooltipContent>{isTesting ? t('card.testing') : t('card.test')}</TooltipContent>
                    </Tooltip>
                )}

                {(!showConfirmDelete || !confirmDelete) && (
                    <motion.button
                        layoutId={`delete-btn-member-${layoutScope ?? 'default'}-${member.id}`}
                        type="button"
                        onClick={() => showConfirmDelete ? setConfirmDelete(true) : onRemove(member.id)}
                        className="p-1 rounded hover:bg-destructive/10 hover:text-destructive transition-colors"
                        initial={false}
                        animate={{ opacity: 1, x: 0 }}
                        transition={{ duration: 0.15 }}
                        style={{ pointerEvents: 'auto' }}
                    >
                        <X className="size-3" />
                    </motion.button>
                )}

                <AnimatePresence>
                    {showConfirmDelete && confirmDelete && (
                        <motion.div
                            layoutId={`delete-btn-member-${layoutScope ?? 'default'}-${member.id}`}
                            className="absolute inset-0 flex items-center justify-center gap-2 bg-destructive p-1.5 rounded-lg"
                            transition={{ type: 'spring', stiffness: 400, damping: 30 }}
                        >
                            <button
                                type="button"
                                onClick={() => setConfirmDelete(false)}
                                className="flex h-6 w-6 items-center justify-center rounded-md bg-destructive-foreground/20 text-destructive-foreground transition-all hover:bg-destructive-foreground/30 active:scale-95"
                            >
                                <X className="h-3 w-3" />
                            </button>
                            <button
                                type="button"
                                onClick={() => onRemove(member.id)}
                                className="flex-1 h-6 flex items-center justify-center gap-1.5 rounded-md bg-destructive-foreground text-destructive text-xs font-semibold transition-all hover:bg-destructive-foreground/90 active:scale-[0.98]"
                            >
                                <Trash2 className="h-3 w-3" />
                            </button>
                        </motion.div>
                    )}
                </AnimatePresence>
            </div>
        </div>
    );
}

export interface MemberListProps {
    members: SelectedMember[];
    onReorder: (members: SelectedMember[]) => void;
    onRemove: (id: string) => void;
    onWeightChange?: (id: string, weight: number) => void;
    onRetryCountChange?: (id: string, retryCount: number) => void;
    onRetryIntervalChange?: (id: string, retryInterval: number) => void;
    onTest?: (id: string) => void;
    testingId?: string | null;
    testingAll?: boolean;
    autoScrollOnAdd?: boolean;
    onDragStart?: () => void;
    onDrop?: (members: SelectedMember[]) => void;
    onDragFinish?: () => void;
    removingIds?: Set<string>;
    showWeight?: boolean;
    showRetry?: boolean;
    showTestAction?: boolean;
    showConfirmDelete?: boolean;
    layoutScope?: string;
}

export function MemberList({
    members,
    onReorder,
    onRemove,
    onWeightChange,
    onRetryCountChange,
    onRetryIntervalChange,
    onTest,
    testingId,
    testingAll = false,
    autoScrollOnAdd = true,
    onDragStart,
    onDrop,
    onDragFinish,
    removingIds = new Set(),
    showWeight = false,
    showRetry = false,
    showTestAction = false,
    showConfirmDelete = true,
    layoutScope: externalLayoutScope,
}: MemberListProps) {
    const internalLayoutScope = useId();
    const layoutScope = externalLayoutScope ?? internalLayoutScope;

    const scrollContainerRef = useRef<HTMLDivElement | null>(null);
    const prevMemberCountRef = useRef<number>(0);
    const hasMountedRef = useRef(false);

    const visibleCount = members.filter((m) => !removingIds.has(m.id)).length;
    const isEmpty = visibleCount === 0;
    const t = useTranslations('group');

    useEffect(() => {
        if (!hasMountedRef.current) {
            hasMountedRef.current = true;
            prevMemberCountRef.current = members.length;
            return;
        }

        if (!autoScrollOnAdd) {
            prevMemberCountRef.current = members.length;
            return;
        }

        const hasNewMember = members.length > prevMemberCountRef.current;
        if (hasNewMember) {
            requestAnimationFrame(() => {
                const el = scrollContainerRef.current;
                if (!el) return;
                el.scrollTo({ top: el.scrollHeight, behavior: 'smooth' });
            });
        }

        prevMemberCountRef.current = members.length;
    }, [members.length, autoScrollOnAdd]);

    const handleDragEnd = (result: DropResult) => {
        try {
            const { destination, source } = result;
            if (!destination) return;
            if (destination.index === source.index) return;

            const next = reorderList(members, source.index, destination.index);
            onReorder(next);
            onDrop?.(next);
        } finally {
            onDragFinish?.();
        }
    };

    return (
        <div className="relative h-full min-h-0">
            <div
                className={cn(
                    'absolute inset-0 flex flex-col items-center justify-center gap-2 text-muted-foreground',
                    'transition-opacity duration-200 ease-out',
                    isEmpty ? 'opacity-100' : 'opacity-0 pointer-events-none'
                )}
            >
                <Layers className="size-10 opacity-40" />
                <span className="text-sm">{t('card.empty')}</span>
            </div>

            <div
                className={cn(
                    'h-full overflow-y-auto transition-opacity duration-200',
                    isEmpty ? 'opacity-0' : 'opacity-100'
                )}
                ref={scrollContainerRef}
            >
                <DragDropContext
                    onDragStart={() => onDragStart?.()}
                    onDragEnd={handleDragEnd}
                >
                    <Droppable droppableId={`members-${layoutScope}`}>
                        {(droppableProvided) => (
                            <div
                                ref={droppableProvided.innerRef}
                                {...droppableProvided.droppableProps}
                                className="p-2 flex flex-col space-y-1.5"
                            >
                                {members.map((member, index) => (
                                    <Draggable
                                        key={member.id}
                                        draggableId={member.id}
                                        index={index}
                                        isDragDisabled={removingIds.has(member.id)}
                                    >
                                        {(draggableProvided, snapshot) => (
                                            <MemberItem
                                                member={member}
                                                onRemove={onRemove}
                                                onWeightChange={onWeightChange}
                                                onRetryCountChange={onRetryCountChange}
                                                onRetryIntervalChange={onRetryIntervalChange}
                                                onTest={onTest}
                                                isTesting={testingAll || testingId === member.id}
                                                isRemoving={removingIds.has(member.id)}
                                                index={index}
                                                showWeight={showWeight}
                                                showRetry={showRetry}
                                                showTestAction={showTestAction}
                                                showConfirmDelete={showConfirmDelete}
                                                layoutScope={layoutScope}
                                                dnd={{
                                                    innerRef: draggableProvided.innerRef,
                                                    draggableProps: draggableProvided.draggableProps,
                                                    dragHandleProps: draggableProvided.dragHandleProps,
                                                    isDragging: snapshot.isDragging,
                                                }}
                                            />
                                        )}
                                    </Draggable>
                                ))}
                                {droppableProvided.placeholder}
                            </div>
                        )}
                    </Droppable>
                </DragDropContext>
            </div>
        </div>
    );
}
