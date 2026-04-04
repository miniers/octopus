import { useEffect, useState } from 'react';
import {
    DragDropContext,
    Draggable,
    Droppable,
    type DropResult,
} from '@hello-pangea/dnd';
import { Check, CheckCircle2, GripVertical, Loader2, XCircle } from 'lucide-react';
import { useTranslations } from 'next-intl';
import { toast } from '@/components/common/Toast';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import {
    type Channel,
    type TestModelResult,
    useTestChannelModels,
    useUpdateChannel,
} from '@/api/endpoints/channel';

type DisplayModel = {
    id: string;
    name: string;
};

function splitModelNames(value?: string): string[] {
    return value?.split(',').map((item) => item.trim()).filter(Boolean) ?? [];
}

function buildDisplayModelsFromValues(model: string, customModel: string, modelOrder: string): DisplayModel[] {
    const sourceNames = [...splitModelNames(model), ...splitModelNames(customModel)];
    const uniqueNames: string[] = [];
    const seen = new Set<string>();

    for (const name of sourceNames) {
        if (seen.has(name)) continue;
        seen.add(name);
        uniqueNames.push(name);
    }

    const nameSet = new Set(uniqueNames);
    const orderedNames: string[] = [];
    const orderedSeen = new Set<string>();

    for (const name of splitModelNames(modelOrder)) {
        if (!nameSet.has(name) || orderedSeen.has(name)) continue;
        orderedSeen.add(name);
        orderedNames.push(name);
    }

    for (const name of uniqueNames) {
        if (orderedSeen.has(name)) continue;
        orderedSeen.add(name);
        orderedNames.push(name);
    }

    return orderedNames.map((name) => ({ id: name, name }));
}

function reorderList<T>(list: T[], startIndex: number, endIndex: number): T[] {
    const next = [...list];
    const [moved] = next.splice(startIndex, 1);
    next.splice(endIndex, 0, moved);
    return next;
}

function buildDisplayModels(channel: Channel): DisplayModel[] {
    return buildDisplayModelsFromValues(channel.model, channel.custom_model, channel.model_order);
}

function Checkbox({
    checked,
    onChange,
}: {
    checked: boolean;
    onChange: (checked: boolean) => void;
}) {
    return (
        <div
            className="mt-0.5 flex size-4 shrink-0 cursor-pointer items-center justify-center rounded border border-primary transition-colors hover:bg-primary/10"
            onClick={() => onChange(!checked)}
        >
            {checked && <Check className="h-3 w-3 text-primary" />}
        </div>
    );
}

interface ModelTabContentProps {
    channel: Channel;
}

export function ModelTabContent({ channel }: ModelTabContentProps) {
    const t = useTranslations('channel.models');
    const testModels = useTestChannelModels();
    const updateChannel = useUpdateChannel();
    const [selectedModels, setSelectedModels] = useState<Set<string>>(new Set());
    const [testResults, setTestResults] = useState<Map<string, TestModelResult>>(new Map());
    const [orderedModels, setOrderedModels] = useState<DisplayModel[]>(() => buildDisplayModels(channel));
    const [isTesting, setIsTesting] = useState(false);
    const { custom_model: customModel, model, model_order: modelOrder } = channel;

    useEffect(() => {
        setOrderedModels(buildDisplayModelsFromValues(model, customModel, modelOrder));
    }, [customModel, model, modelOrder]);

    useEffect(() => {
        setSelectedModels(new Set());
        setTestResults(new Map());
    }, [channel.id]);

    useEffect(() => {
        const available = new Set(orderedModels.map((model) => model.name));
        setSelectedModels((prev) => new Set(Array.from(prev).filter((name) => available.has(name))));
        setTestResults((prev) => new Map(Array.from(prev.entries()).filter(([name]) => available.has(name))));
    }, [orderedModels]);

    const allModelNames = orderedModels.map((model) => model.name);

    const handleToggleAll = () => {
        if (selectedModels.size === allModelNames.length) {
            setSelectedModels(new Set());
            return;
        }
        setSelectedModels(new Set(allModelNames));
    };

    const handleTest = async (models: string[]) => {
        if (models.length === 0 || isTesting) return;

        setIsTesting(true);
        try {
            const results = await testModels.mutateAsync({
                channel_id: channel.id,
                models,
            });

            setTestResults((prev) => {
                const next = new Map(prev);
                for (const result of results) {
                    next.set(result.model, result);
                }
                return next;
            });
        } catch (error) {
            const description = error instanceof Error ? error.message : undefined;
            toast.error(t('testRequestFailed'), { description });
        } finally {
            setIsTesting(false);
        }
    };

    const handleTestFirst = () => {
        if (allModelNames.length === 0) return;
        handleTest([allModelNames[0]]);
    };

    const handleTestSelected = () => {
        const modelsToTest = orderedModels
            .filter((model) => selectedModels.has(model.name))
            .map((model) => model.name);
        if (modelsToTest.length === 0) return;
        handleTest(modelsToTest);
    };

    const handleDragEnd = (result: DropResult) => {
        const { destination, source } = result;
        if (!destination) return;
        if (destination.index === source.index) return;
        if (updateChannel.isPending) return;

        const previousModels = orderedModels;
        const nextModels = reorderList(orderedModels, source.index, destination.index);
        const nextOrder = nextModels.map((model) => model.name).join(',');
        const previousOrder = previousModels.map((model) => model.name).join(',');

        setOrderedModels(nextModels);
        if (nextOrder === previousOrder) return;

        updateChannel.mutate(
            {
                id: channel.id,
                model_order: nextOrder,
            },
            {
                onError: (error) => {
                    setOrderedModels(previousModels);
                    const description = error instanceof Error ? error.message : undefined;
                    toast.error(t('saveOrderFailed'), { description });
                },
            }
        );
    };

    return (
        <div className="max-h-[60vh] space-y-4 overflow-y-auto">
            {allModelNames.length === 0 ? (
                <div className="py-12 text-center text-muted-foreground">
                    {t('noModels')}
                </div>
            ) : (
                <>
                    <div className="flex items-start justify-between gap-3">
                        <div className="space-y-1">
                            <Button
                                onClick={handleToggleAll}
                                variant="ghost"
                                size="sm"
                                className="h-8"
                            >
                                {selectedModels.size === allModelNames.length ? t('deselectAll') : t('selectAll')}
                            </Button>
                            <div className="text-xs text-muted-foreground">
                                {updateChannel.isPending ? t('savingOrder') : t('dragHint')}
                            </div>
                        </div>

                        <div className="flex flex-wrap items-center justify-end gap-2">
                            {selectedModels.size > 0 && (
                                <span className="text-xs text-muted-foreground">
                                    {t('selectedCount', { count: selectedModels.size })}
                                </span>
                            )}
                            {selectedModels.size > 0 && (
                                <Button
                                    onClick={handleTestSelected}
                                    disabled={isTesting}
                                    variant="outline"
                                    size="sm"
                                    className="h-8"
                                >
                                    {t('testSelected')}
                                </Button>
                            )}
                            <Button
                                onClick={handleTestFirst}
                                disabled={isTesting}
                                size="sm"
                                className="h-8"
                            >
                                {isTesting ? (
                                    <>
                                        <Loader2 className="mr-1 h-4 w-4 animate-spin" />
                                        {t('testing')}
                                    </>
                                ) : (
                                    t('test')
                                )}
                            </Button>
                        </div>
                    </div>

                    <DragDropContext onDragEnd={handleDragEnd}>
                        <Droppable droppableId={`channel-models-${channel.id}`}>
                            {(droppableProvided) => (
                                <div
                                    ref={droppableProvided.innerRef}
                                    {...droppableProvided.droppableProps}
                                    className="space-y-2"
                                >
                                    {orderedModels.map((model, index) => {
                                        const isSelected = selectedModels.has(model.name);
                                        const result = testResults.get(model.name);

                                        return (
                                            <Draggable
                                                key={model.id}
                                                draggableId={model.id}
                                                index={index}
                                                isDragDisabled={updateChannel.isPending || isTesting}
                                            >
                                                {(draggableProvided, snapshot) => (
                                                    <div
                                                        ref={draggableProvided.innerRef}
                                                        {...draggableProvided.draggableProps}
                                                        className="rounded-xl"
                                                        style={{
                                                            ...draggableProvided.draggableProps.style,
                                                            ...(snapshot.isDragging ? { zIndex: 10 } : null),
                                                        }}
                                                    >
                                                        <div
                                                            className={cn(
                                                                'flex items-start gap-3 rounded-xl border p-3 transition-colors',
                                                                snapshot.isDragging ? 'border-primary/40 bg-accent/15 shadow-lg' : 'hover:bg-accent/5'
                                                            )}
                                                        >
                                                            <div
                                                                {...draggableProvided.dragHandleProps}
                                                                className="mt-0.5 cursor-grab rounded p-0.5 text-muted-foreground transition-colors hover:bg-muted active:cursor-grabbing"
                                                            >
                                                                <GripVertical className="h-4 w-4" />
                                                            </div>

                                                            <Checkbox
                                                                checked={isSelected}
                                                                onChange={(checked) => {
                                                                    const next = new Set(selectedModels);
                                                                    if (checked) next.add(model.name);
                                                                    else next.delete(model.name);
                                                                    setSelectedModels(next);
                                                                }}
                                                            />

                                                            <div className="min-w-0 flex-1 space-y-2">
                                                                <div className="flex items-center gap-2">
                                                                    <span className="flex size-5 shrink-0 items-center justify-center rounded-md bg-primary/10 text-xs font-semibold text-primary">
                                                                        {index + 1}
                                                                    </span>
                                                                    <span className="min-w-0 flex-1 select-all break-all font-mono text-sm">
                                                                        {model.name}
                                                                    </span>
                                                                </div>

                                                                {result?.error && (
                                                                    <div
                                                                        className={cn(
                                                                            'rounded-lg px-3 py-2 text-xs whitespace-pre-wrap break-words',
                                                                            result.passed
                                                                                ? 'bg-muted/40 text-muted-foreground'
                                                                                : 'bg-red-500/10 text-red-700 dark:text-red-300'
                                                                        )}
                                                                    >
                                                                        {result.error}
                                                                    </div>
                                                                )}
                                                            </div>

                                                            {result && (
                                                                <div className="flex shrink-0 items-center gap-2 pl-2">
                                                                    {result.delay !== undefined && (
                                                                        <span className="text-xs text-muted-foreground">
                                                                            {result.delay}ms
                                                                        </span>
                                                                    )}
                                                                    <Badge
                                                                        variant="secondary"
                                                                        className={result.passed ? 'bg-green-500/15 text-green-700 dark:text-green-400' : 'bg-red-500/15 text-red-700 dark:text-red-400'}
                                                                    >
                                                                        {result.passed ? (
                                                                            <>
                                                                                <CheckCircle2 className="mr-1 h-3 w-3" />
                                                                                {t('testPassed')}
                                                                            </>
                                                                        ) : (
                                                                            <>
                                                                                <XCircle className="mr-1 h-3 w-3" />
                                                                                {t('testFailed')}
                                                                            </>
                                                                        )}
                                                                    </Badge>
                                                                </div>
                                                            )}
                                                        </div>
                                                    </div>
                                                )}
                                            </Draggable>
                                        );
                                    })}
                                    {droppableProvided.placeholder}
                                </div>
                            )}
                        </Droppable>
                    </DragDropContext>

                    {testResults.size > 0 && (
                        <div className="text-xs text-muted-foreground">
                            {t('testSummary', {
                                total: testResults.size,
                                passed: Array.from(testResults.values()).filter((result) => result.passed).length,
                            })}
                        </div>
                    )}
                </>
            )}
        </div>
    );
}
