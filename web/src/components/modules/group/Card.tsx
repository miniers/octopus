'use client';

import { useState, useMemo, useCallback, useEffect, useRef } from 'react';
import { Trash2, X, Pencil, Play, LoaderCircle } from 'lucide-react';
import { motion, AnimatePresence } from 'motion/react';
import { type Group, useDeleteGroup, useTestGroup, useTestGroupItem, useUpdateGroup } from '@/api/endpoints/group';
import { useModelChannelList } from '@/api/endpoints/model';
import { useTranslations } from 'next-intl';
import { cn } from '@/lib/utils';
import { toast } from '@/components/common/Toast';
import { CopyIconButton } from '@/components/common/CopyButton';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/animate-ui/components/animate/tooltip';
import type { SelectedMember } from './ItemList';
import { MemberList } from './ItemList';
import { GroupEditor, type GroupEditorValues } from './Editor';
import { buildChannelNameByModelKey, modelChannelKey, MODE_LABELS } from './utils';
import { GroupMode, type GroupUpdateRequest } from '@/api/endpoints/group';
import {
    MorphingDialog,
    MorphingDialogClose,
    MorphingDialogContainer,
    MorphingDialogContent,
    MorphingDialogDescription,
    MorphingDialogTitle,
    MorphingDialogTrigger,
    useMorphingDialog,
} from '@/components/ui/morphing-dialog';

interface EditDialogContentProps {
    group: Group;
    displayMembers: SelectedMember[];
    isSubmitting: boolean;
    onSubmit: (values: GroupEditorValues, onDone?: () => void) => void;
}

function EditDialogContent({ group, displayMembers, isSubmitting, onSubmit }: EditDialogContentProps) {
    const { setIsOpen } = useMorphingDialog();
    const t = useTranslations('group');
    return (
        <>
            <MorphingDialogTitle className="shrink-0">
                <header className="mb-3 flex items-center justify-between">
                    <h2 className="text-2xl font-bold text-card-foreground">
                        {t('detail.actions.edit')}
                    </h2>
                    <MorphingDialogClose className="relative right-0 top-0" />
                </header>
            </MorphingDialogTitle>
            <MorphingDialogDescription className="flex-1 min-h-0 overflow-hidden">
                <GroupEditor
                    key={`edit-group-${group.id}`}
                    initial={{
                        name: group.name,
                        match_regex: group.match_regex ?? '',
                        mode: group.mode,
                        first_token_time_out: group.first_token_time_out ?? 0,
                        session_keep_time: group.session_keep_time ?? 0,
                        members: displayMembers,
                    }}
                    submitText={t('detail.actions.save')}
                    submittingText={t('create.submitting')}
                    isSubmitting={isSubmitting}
                    onCancel={() => setIsOpen(false)}
                    onSubmit={(v) => onSubmit(v, () => setIsOpen(false))}
                />
            </MorphingDialogDescription>
        </>
    );
}

export function GroupCard({ group }: { group: Group }) {
    const t = useTranslations('group');
    const updateGroup = useUpdateGroup();
    const deleteGroup = useDeleteGroup();
    const testGroup = useTestGroup();
    const testGroupItem = useTestGroupItem();
    const { data: modelChannels = [] } = useModelChannelList();

    const [confirmDelete, setConfirmDelete] = useState(false);
    const [memberDrafts, setMemberDrafts] = useState<Record<string, Partial<SelectedMember>>>({});
    const [memberOrder, setMemberOrder] = useState<string[]>([]);
    const [testingMemberId, setTestingMemberId] = useState<string | null>(null);
    const isDragging = useRef(false);
    const hasOverlay = updateGroup.isPending || testGroup.isPending || testGroupItem.isPending;
    const isGroupTesting = testGroup.isPending;
    const isItemTesting = testGroupItem.isPending;
    const isAnyTesting = isGroupTesting || isItemTesting;

    const channelNameByKey = useMemo(() => buildChannelNameByModelKey(modelChannels), [modelChannels]);
    const enabledByKey = useMemo(() => {
        const map = new Map<string, boolean>();
        modelChannels.forEach((mc) => {
            map.set(modelChannelKey(mc.channel_id, mc.name), mc.enabled);
        });
        return map;
    }, [modelChannels]);

    const displayMembers = useMemo((): SelectedMember[] =>
        [...(group.items || [])]
            .sort((a, b) => a.priority - b.priority)
            .map((item) => ({
                id: modelChannelKey(item.channel_id, item.model_name),
                name: item.model_name,
                enabled: enabledByKey.get(modelChannelKey(item.channel_id, item.model_name)) ?? true,
                channel_id: item.channel_id,
                channel_name: channelNameByKey.get(modelChannelKey(item.channel_id, item.model_name)) ?? `Channel ${item.channel_id}`,
                item_id: item.id,
                weight: item.weight,
                retry_count: item.retry_count ?? 0,
                retry_interval: item.retry_interval ?? 0,
                latest_status: item.latest_status,
                latest_error: item.latest_error,
                latest_delay: item.latest_delay,
                latest_source: item.latest_source,
                latest_observed_at: item.latest_observed_at,
            })),
        [group.items, channelNameByKey, enabledByKey]
    );

    const displayMembersByID = useMemo(() => new Map(displayMembers.map((member) => [member.id, member])), [displayMembers]);

    const orderedMemberIDs = useMemo(() => {
        const displayIDs = displayMembers.map((member) => member.id);
        if (memberOrder.length === 0 || !hasOverlay) {
            return displayIDs;
        }
        const displayIDSet = new Set(displayIDs);
        const nextOrder = memberOrder.filter((id) => displayIDSet.has(id));
        for (const id of displayIDs) {
            if (!nextOrder.includes(id)) {
                nextOrder.push(id);
            }
        }
        return nextOrder;
    }, [displayMembers, hasOverlay, memberOrder]);

    const members = useMemo(() => orderedMemberIDs
        .map((id) => {
            const member = displayMembersByID.get(id);
            if (!member) return null;
            const draft = hasOverlay ? memberDrafts[id] : undefined;
            return draft ? { ...member, ...draft } : member;
        })
        .filter((member): member is SelectedMember => member !== null), [displayMembersByID, hasOverlay, memberDrafts, orderedMemberIDs]);

    useEffect(() => {
        if (hasOverlay) return;
        if (Object.keys(memberDrafts).length === 0 && memberOrder.length === 0) return;
        const timer = window.setTimeout(() => {
            setMemberDrafts({});
            setMemberOrder([]);
        }, 0);
        return () => window.clearTimeout(timer);
    }, [hasOverlay, memberDrafts, memberOrder, displayMembers]);

    const onSuccess = useCallback(() => toast.success(t('toast.updated')), [t]);
    const onError = useCallback((error: Error) => toast.error(t('toast.updateFailed'), { description: error.message }), [t]);

    const isUpdatingMode = (() => {
        if (!updateGroup.isPending) return false;
        const v = updateGroup.variables;
        if (typeof v !== 'object' || v === null) return false;
        return 'mode' in v && typeof (v as { mode?: unknown }).mode === 'number';
    })();

    const originalById = useMemo(() => {
        const map = new Map<number, { priority: number; weight: number; retryCount: number; retryInterval: number }>();
        (group.items || []).forEach((item) => {
            if (item.id !== undefined) {
                map.set(item.id, {
                    priority: item.priority,
                    weight: item.weight,
                    retryCount: item.retry_count ?? 0,
                    retryInterval: item.retry_interval ?? 0,
                });
            }
        });
        return map;
    }, [group.items]);

    const handleDragStart = useCallback(() => { isDragging.current = true; }, []);
    const handleDragFinish = useCallback(() => { isDragging.current = false; }, []);
    const handleReorder = useCallback((nextMembers: SelectedMember[]) => {
        setMemberOrder(nextMembers.map((member) => member.id));
    }, []);

    const buildItemsToUpdate = useCallback((nextMembers: SelectedMember[]) => nextMembers
        .map((m, i) => ({ member: m, newPriority: i + 1 }))
        .filter(({ member, newPriority }) => {
            if (!member.item_id) return false;
            const orig = originalById.get(member.item_id);
            if (!orig) return false;
            return orig.priority !== newPriority
                || orig.weight !== (member.weight ?? 1)
                || orig.retryCount !== (member.retry_count ?? 0)
                || orig.retryInterval !== (member.retry_interval ?? 0);
        })
        .map(({ member, newPriority }) => ({
            id: member.item_id!,
            priority: newPriority,
            weight: member.weight ?? 1,
            retry_count: member.retry_count ?? 0,
            retry_interval: member.retry_interval ?? 0,
        })), [originalById]);

    const persistMembers = useCallback((nextMembers: SelectedMember[]) => {
        const itemsToUpdate = buildItemsToUpdate(nextMembers);
        if (itemsToUpdate.length > 0 && group.id) {
            updateGroup.mutate({ id: group.id, items_to_update: itemsToUpdate }, { onSuccess, onError });
        }
    }, [buildItemsToUpdate, group.id, onError, onSuccess, updateGroup]);

    const handleDropReorder = useCallback((nextMembers: SelectedMember[]) => {
        setMemberOrder(nextMembers.map((member) => member.id));
        persistMembers(nextMembers);
    }, [persistMembers]);

    const handleRemoveMember = useCallback((id: string) => {
        const member = members.find((m) => m.id === id);
        if (member?.item_id !== undefined) updateGroup.mutate({ id: group.id!, items_to_delete: [member.item_id] }, { onSuccess, onError });
    }, [members, group.id, updateGroup, onSuccess, onError]);

    const updateMemberDrafts = useCallback((id: string, patch: Partial<SelectedMember>) => {
        const nextMembers = members.map((member) => member.id === id ? { ...member, ...patch } : member);
        setMemberDrafts((prev) => ({
            ...prev,
            [id]: {
                ...prev[id],
                ...patch,
            },
        }));
        persistMembers(nextMembers);
    }, [members, persistMembers]);

    const handleWeightChange = useCallback((id: string, weight: number) => {
        updateMemberDrafts(id, { weight });
    }, [updateMemberDrafts]);

    const handleRetryCountChange = useCallback((id: string, retryCount: number) => {
        updateMemberDrafts(id, { retry_count: retryCount });
    }, [updateMemberDrafts]);

    const handleRetryIntervalChange = useCallback((id: string, retryInterval: number) => {
        updateMemberDrafts(id, { retry_interval: retryInterval });
    }, [updateMemberDrafts]);

    const handleTestGroup = useCallback(() => {
        if (!group.id) return;
        testGroup.mutate(group.id, {
            onSuccess: () => toast.success(t('toast.updated')),
            onError: (error) => toast.error(t('toast.updateFailed'), { description: error.message }),
        });
    }, [group.id, t, testGroup]);

    const handleTestMember = useCallback((id: string) => {
        const member = members.find((m) => m.id === id);
        if (!member?.item_id) return;
        setTestingMemberId(id);
        testGroupItem.mutate(member.item_id, {
            onSuccess: () => toast.success(t('toast.updated')),
            onError: (error) => toast.error(t('toast.updateFailed'), { description: error.message }),
            onSettled: () => setTestingMemberId(null),
        });
    }, [members, t, testGroupItem]);

    const handleSubmitEdit = useCallback((values: GroupEditorValues, onDone?: () => void) => {
        if (!group.id) return;

        const originalItems = [...(group.items || [])].sort((a, b) => a.priority - b.priority);
        const originalMap = new Map<number, { priority: number; weight: number; retryCount: number; retryInterval: number }>();
        const originalIds = new Set<number>();
        originalItems.forEach((it) => {
            if (typeof it.id === 'number') {
                originalIds.add(it.id);
                originalMap.set(it.id, {
                    priority: it.priority,
                    weight: it.weight,
                    retryCount: it.retry_count ?? 0,
                    retryInterval: it.retry_interval ?? 0,
                });
            }
        });

        const newIds = new Set<number>();
        values.members.forEach((m) => { if (typeof m.item_id === 'number') newIds.add(m.item_id); });

        const items_to_delete = Array.from(originalIds).filter((id) => !newIds.has(id));

        const items_to_add = values.members
            .map((m, idx) => ({ m, priority: idx + 1 }))
            .filter(({ m }) => typeof m.item_id !== 'number')
            .map(({ m, priority }) => ({
                channel_id: m.channel_id,
                model_name: m.name,
                priority,
                weight: m.weight ?? 1,
                retry_count: m.retry_count ?? 0,
                retry_interval: m.retry_interval ?? 0,
            }));

        const items_to_update = values.members
            .map((m, idx) => ({ m, priority: idx + 1 }))
            .filter(({ m }) => typeof m.item_id === 'number')
            .map(({ m, priority }) => {
                const id = m.item_id!;
                const orig = originalMap.get(id);
                const weight = m.weight ?? 1;
                const retryCount = m.retry_count ?? 0;
                const retryInterval = m.retry_interval ?? 0;
                if (!orig) return null;
                if (orig.priority === priority && orig.weight === weight && orig.retryCount === retryCount && orig.retryInterval === retryInterval) return null;
                return { id, priority, weight, retry_count: retryCount, retry_interval: retryInterval };
            })
            .filter((x): x is { id: number; priority: number; weight: number; retry_count: number; retry_interval: number } => x !== null);

        const payload: GroupUpdateRequest = { id: group.id };
        const nextName = values.name.trim();
        const nextRegex = (values.match_regex ?? '').trim();
        const nextFirstTokenTimeOut = values.first_token_time_out ?? 0;
        const nextSessionKeepTime = values.session_keep_time ?? 0;

        if (nextName && nextName !== group.name) payload.name = nextName;
        if (values.mode !== group.mode) payload.mode = values.mode;
        if (nextRegex !== (group.match_regex ?? '')) payload.match_regex = nextRegex;
        if (nextFirstTokenTimeOut !== (group.first_token_time_out ?? 0)) payload.first_token_time_out = nextFirstTokenTimeOut;
        if (nextSessionKeepTime !== (group.session_keep_time ?? 0)) payload.session_keep_time = nextSessionKeepTime;
        if (items_to_add.length) payload.items_to_add = items_to_add;
        if (items_to_update.length) payload.items_to_update = items_to_update;
        if (items_to_delete.length) payload.items_to_delete = items_to_delete;

        if (Object.keys(payload).length === 1) {
            onDone?.();
            return;
        }

        updateGroup.mutate(payload, {
            onSuccess: () => {
                onSuccess();
                onDone?.();
            },
            onError,
        });
    }, [group.first_token_time_out, group.session_keep_time, group.id, group.items, group.match_regex, group.mode, group.name, onSuccess, onError, updateGroup]);

    return (
        <article className="flex flex-col rounded-3xl border border-border bg-card text-card-foreground p-4 custom-shadow">
            <header className="flex items-start justify-between mb-3 relative overflow-visible rounded-xl -mx-1 px-1 -my-1 py-1">
                <div className="relative flex-1 mr-2 min-w-0 group/title">
                    <Tooltip side="top" sideOffset={10} align="center">
                        <TooltipTrigger asChild>
                            <h3 className="text-lg font-bold truncate">{group.name}</h3>
                        </TooltipTrigger>
                        <TooltipContent key={group.name}>{group.name}</TooltipContent>
                    </Tooltip>
                </div>

                <div className="flex items-center gap-1 shrink-0">
                    <Tooltip side="top" sideOffset={10} align="center">
                        <TooltipTrigger asChild>
                            <button type="button" onClick={handleTestGroup} disabled={isAnyTesting} className="p-1.5 rounded-lg transition-colors hover:bg-muted text-muted-foreground hover:text-foreground disabled:opacity-50">
                                {isGroupTesting ? <LoaderCircle className="size-4 animate-spin" /> : <Play className="size-4" />}
                            </button>
                        </TooltipTrigger>
                        <TooltipContent>{testGroup.isPending ? t('card.testing') : t('card.testAll')}</TooltipContent>
                    </Tooltip>
                    <MorphingDialog>
                        <MorphingDialogTrigger className="p-1.5 rounded-lg transition-colors hover:bg-muted text-muted-foreground hover:text-foreground">
                            <Tooltip side="top" sideOffset={10} align="center">
                                <TooltipTrigger asChild>
                                    <Pencil className="size-4" />
                                </TooltipTrigger>
                                <TooltipContent>{t('detail.actions.edit')}</TooltipContent>
                            </Tooltip>
                        </MorphingDialogTrigger>

                        <MorphingDialogContainer>
                            <MorphingDialogContent className="relative w-screen max-w-full md:max-w-4xl bg-card text-card-foreground px-6 py-4 rounded-3xl h-[calc(100vh-2rem)] flex flex-col overflow-hidden">
                                <EditDialogContent
                                    group={group}
                                    displayMembers={displayMembers}
                                    isSubmitting={updateGroup.isPending}
                                    onSubmit={handleSubmitEdit}
                                />
                            </MorphingDialogContent>
                        </MorphingDialogContainer>
                    </MorphingDialog>

                    <Tooltip side="top" sideOffset={10} align="center">
                        <TooltipTrigger>
                            <CopyIconButton
                                text={group.name}
                                className="p-1.5 rounded-lg transition-colors hover:bg-muted text-muted-foreground hover:text-foreground"
                                copyIconClassName="size-4"
                                checkIconClassName="size-4 text-primary"
                            />
                        </TooltipTrigger>
                        <TooltipContent>{t('detail.actions.copyName')}</TooltipContent>
                    </Tooltip>
                    {!confirmDelete && (
                        <Tooltip side="top" sideOffset={10} align="center">
                            <TooltipTrigger>
                                <motion.button layoutId={`delete-btn-group-${group.id}`} type="button" onClick={() => setConfirmDelete(true)} className="p-1.5 rounded-lg hover:bg-destructive/10 text-muted-foreground hover:text-destructive transition-colors">
                                    <Trash2 className="size-4" />
                                </motion.button>
                            </TooltipTrigger>
                            <TooltipContent>{t('detail.actions.delete')}</TooltipContent>
                        </Tooltip>
                    )}
                </div>

                <AnimatePresence>
                    {confirmDelete && (
                        <motion.div layoutId={`delete-btn-group-${group.id}`} className="absolute inset-0 flex items-center justify-center gap-2 bg-destructive p-2 rounded-xl" transition={{ type: 'spring', stiffness: 400, damping: 30 }}>
                            <button type="button" onClick={() => setConfirmDelete(false)} className="flex h-7 w-7 items-center justify-center rounded-lg bg-destructive-foreground/20 text-destructive-foreground transition-all hover:bg-destructive-foreground/30 active:scale-95">
                                <X className="size-4" />
                            </button>
                            <button type="button" onClick={() => group.id && deleteGroup.mutate(group.id, { onSuccess: () => toast.success(t('toast.deleted')) })} disabled={deleteGroup.isPending} className="flex-1 h-7 flex items-center justify-center gap-2 rounded-lg bg-destructive-foreground text-destructive text-sm font-semibold transition-all hover:bg-destructive-foreground/90 active:scale-[0.98] disabled:opacity-50 disabled:cursor-not-allowed">
                                <Trash2 className="size-3.5" />
                                {t('detail.actions.confirmDelete')}
                            </button>
                        </motion.div>
                    )}
                </AnimatePresence>
            </header>

            <div className="flex gap-1 mb-3">
                {([GroupMode.RoundRobin, GroupMode.Random, GroupMode.Failover, GroupMode.Weighted] as const).map((m) => (
                    <button
                        key={m}
                        type="button"
                        aria-disabled={isUpdatingMode || !group.id}
                        onClick={() => {
                            if (isUpdatingMode || !group.id) return;
                            if (m === group.mode) return;
                            updateGroup.mutate({ id: group.id!, mode: m }, { onSuccess, onError });
                        }}
                        className={cn(
                            'flex-1 py-1 text-xs rounded-lg transition-colors',
                            group.mode === m ? 'bg-primary text-primary-foreground' : 'bg-muted hover:bg-muted/80',
                            (!group.id) && 'cursor-not-allowed opacity-50'
                        )}
                    >
                        {t(`mode.${MODE_LABELS[m]}`)}
                    </button>
                ))}
            </div>

            <section className="rounded-xl border border-border/50 bg-muted/30 overflow-hidden relative h-101">
                <MemberList
                    members={members}
                    onReorder={handleReorder}
                    onRemove={handleRemoveMember}
                    onWeightChange={handleWeightChange}
                    onRetryCountChange={handleRetryCountChange}
                    onRetryIntervalChange={handleRetryIntervalChange}
                    onTest={handleTestMember}
                    testingId={testingMemberId}
                    testingAll={isGroupTesting}
                    onDragStart={handleDragStart}
                    onDrop={handleDropReorder}
                    onDragFinish={handleDragFinish}
                    autoScrollOnAdd={false}
                    showWeight={group.mode === GroupMode.Weighted}
                    showTestAction
                    layoutScope={`card-${group.id ?? 'unknown'}`}
                />
            </section>
        </article >
    );
}
