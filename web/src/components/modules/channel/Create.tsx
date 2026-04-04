import { useState } from 'react';
import {
    MorphingDialogClose,
    MorphingDialogTitle,
    MorphingDialogDescription,
    useMorphingDialog,
} from '@/components/ui/morphing-dialog';
import { useCreateChannel, ChannelType, AutoGroupType } from '@/api/endpoints/channel';
import { useTranslations } from 'next-intl';
import { ChannelForm, type ChannelFormData } from './Form';

interface CreateDialogContentProps {
    initialData?: Partial<ChannelFormData>;
    onClose?: () => void;
}

export function CreateDialogContent({ initialData, onClose }: CreateDialogContentProps = {}) {
    const { setIsOpen } = useMorphingDialog();
    const createChannel = useCreateChannel();
    const [formData, setFormData] = useState<ChannelFormData>({
        name: initialData?.name ?? '',
        type: initialData?.type ?? ChannelType.OpenAIChat,
        base_urls: initialData?.base_urls ?? [{ url: '', delay: 0 }],
        custom_header: initialData?.custom_header ?? [],
        channel_proxy: initialData?.channel_proxy ?? '',
        param_override: initialData?.param_override ?? '',
        keys: initialData?.keys ?? [{ enabled: true, channel_key: '', remark: '' }],
        model: initialData?.model ?? '',
        custom_model: initialData?.custom_model ?? '',
        model_order: initialData?.model_order ?? '',
        auto_sync: initialData?.auto_sync ?? false,
        auto_group: initialData?.auto_group ?? AutoGroupType.None,
        enabled: initialData?.enabled ?? true,
        proxy: initialData?.proxy ?? false,
        match_regex: initialData?.match_regex ?? '',
        discount: initialData?.discount ?? 1.0,
    });
    const t = useTranslations('channel.create');

    const handleSubmit = (event: React.FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        const normalizedBaseUrls = (formData.base_urls ?? []).filter((u) => u.url.trim()).map((u) => ({
            url: u.url.trim(),
            delay: Number(u.delay || 0),
        }));
        const normalizedKeys = formData.keys
            .filter((k) => k.channel_key.trim())
            .map((k) => ({ enabled: k.enabled, channel_key: k.channel_key, remark: k.remark ?? '' }));
        const normalizedHeaders = (formData.custom_header ?? [])
            .map((h) => ({ header_key: h.header_key.trim(), header_value: h.header_value }))
            .filter((h) => h.header_key && h.header_value !== '');

        const channelProxy = formData.channel_proxy.trim();
        const paramOverride = formData.param_override.trim();
        createChannel.mutate(
            {
                name: formData.name,
                type: formData.type,
                enabled: formData.enabled,
                base_urls: normalizedBaseUrls,
                keys: normalizedKeys,
                model: formData.model,
                custom_model: formData.custom_model,
                model_order: formData.model_order,
                proxy: formData.proxy,
                auto_sync: formData.auto_sync,
                auto_group: formData.auto_group,
                custom_header: normalizedHeaders,
                channel_proxy: channelProxy,
                param_override: paramOverride,
                match_regex: formData.match_regex.trim(),
                discount: formData.discount,
            },
            {
                onSuccess: () => {
                    setFormData({
                        name: '',
                        type: ChannelType.OpenAIChat,
                        base_urls: [{ url: '', delay: 0 }],
                        custom_header: [],
                        channel_proxy: '',
                        param_override: '',
                        keys: [{ enabled: true, channel_key: '', remark: '' }],
                        model: '',
                        custom_model: '',
                        model_order: '',
                        auto_sync: false,
                        auto_group: AutoGroupType.None,
                        enabled: true,
                        proxy: false,
                        match_regex: '',
                        discount: 1.0,
                    });
                    if (onClose) {
                        onClose();
                    } else {
                        setIsOpen(false);
                    }
                }
            });
    };

    return (
        <div className="w-screen max-w-full md:max-w-xl h-full min-h-0 flex flex-col">
            <MorphingDialogTitle className="shrink-0">
                <header className="mb-6 flex items-center justify-between">
                    <h2 className="text-2xl font-bold text-card-foreground">{t('dialogTitle')}</h2>
                    <MorphingDialogClose
                        className="relative right-0 top-0"
                        variants={{
                            initial: { opacity: 0, scale: 0.8 },
                            animate: { opacity: 1, scale: 1 },
                            exit: { opacity: 0, scale: 0.8 }
                        }}
                    />
                </header>
            </MorphingDialogTitle>
            <MorphingDialogDescription disableLayoutAnimation className="flex-1 min-h-0 overflow-auto">
                <ChannelForm
                    formData={formData}
                    onFormDataChange={setFormData}
                    onSubmit={handleSubmit}
                    isPending={createChannel.isPending}
                    submitText={t('submit')}
                    pendingText={t('submitting')}
                    idPrefix="new-channel"
                />
            </MorphingDialogDescription>
        </div>
    );
}
