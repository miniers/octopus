'use client';

import { useEffect, useState } from 'react';
import { useTranslations } from 'next-intl';
import { Switch } from '@/components/ui/switch';
import { Input } from '@/components/ui/input';
import { useSettingList, useSetSetting, SettingKey } from '@/api/endpoints/setting';
import { toast } from '@/components/common/Toast';
import { ShieldAlert } from 'lucide-react';

export function SettingRectifier() {
  const t = useTranslations('setting');
  const { data: settings } = useSettingList();
  const setSetting = useSetSetting();
  const [enabled, setEnabled] = useState(false);
  const [signature, setSignature] = useState(true);
  const [budget, setBudget] = useState(true);

  useEffect(() => {
    if (!settings) return;
    setEnabled(settings.find(s => s.key === SettingKey.RectifierEnabled)?.value === 'true');
    setSignature(settings.find(s => s.key === SettingKey.RectifierThinkingSignature)?.value !== 'false');
    setBudget(settings.find(s => s.key === SettingKey.RectifierThinkingBudget)?.value !== 'false');
  }, [settings]);

  const persist = (key: string, value: boolean) => {
    setSetting.mutate({ key, value: String(value) }, { onSuccess: () => toast.success(t('saved')) });
  };

  return (
    <div className="rounded-3xl border border-border bg-card p-6 space-y-5">
      <h2 className="text-lg font-bold text-card-foreground flex items-center gap-2">
        <ShieldAlert className="h-5 w-5" />
        {t('rectifier.title')}
      </h2>
      <p className="text-sm text-muted-foreground">{t('rectifier.description')}</p>
      <div className="flex items-center justify-between gap-4">
        <span className="text-sm font-medium">{t('rectifier.enabled')}</span>
        <Switch checked={enabled} onCheckedChange={(checked) => { setEnabled(checked); persist(SettingKey.RectifierEnabled, checked); }} />
      </div>
      <div className="flex items-center justify-between gap-4">
        <span className="text-sm font-medium">{t('rectifier.thinkingSignature')}</span>
        <Switch checked={signature} disabled={!enabled} onCheckedChange={(checked) => { setSignature(checked); persist(SettingKey.RectifierThinkingSignature, checked); }} />
      </div>
      <div className="flex items-center justify-between gap-4">
        <span className="text-sm font-medium">{t('rectifier.thinkingBudget')}</span>
        <Switch checked={budget} disabled={!enabled} onCheckedChange={(checked) => { setBudget(checked); persist(SettingKey.RectifierThinkingBudget, checked); }} />
      </div>
    </div>
  );
}
