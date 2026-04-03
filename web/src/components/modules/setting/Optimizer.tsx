'use client';

import { useEffect, useState } from 'react';
import { useTranslations } from 'next-intl';
import { Switch } from '@/components/ui/switch';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { useSettingList, useSetSetting, SettingKey } from '@/api/endpoints/setting';
import { toast } from '@/components/common/Toast';
import { Cpu } from 'lucide-react';

export function SettingOptimizer() {
  const t = useTranslations('setting');
  const { data: settings } = useSettingList();
  const setSetting = useSetSetting();
  const [enabled, setEnabled] = useState(false);
  const [thinking, setThinking] = useState(true);
  const [cacheInjection, setCacheInjection] = useState(true);
  const [cacheTTL, setCacheTTL] = useState('1h');

  useEffect(() => {
    if (!settings) return;
    setEnabled(settings.find(s => s.key === SettingKey.OptimizerEnabled)?.value === 'true');
    setThinking(settings.find(s => s.key === SettingKey.OptimizerThinking)?.value !== 'false');
    setCacheInjection(settings.find(s => s.key === SettingKey.OptimizerCacheInjection)?.value !== 'false');
    setCacheTTL(settings.find(s => s.key === SettingKey.OptimizerCacheTtl)?.value || '1h');
  }, [settings]);

  const persistBool = (key: string, value: boolean) => {
    setSetting.mutate({ key, value: String(value) }, { onSuccess: () => toast.success(t('saved')) });
  };
  const persistString = (key: string, value: string) => {
    setSetting.mutate({ key, value }, { onSuccess: () => toast.success(t('saved')) });
  };

  return (
    <div className="rounded-3xl border border-border bg-card p-6 space-y-5">
      <h2 className="text-lg font-bold text-card-foreground flex items-center gap-2">
        <Cpu className="h-5 w-5" />
        {t('optimizer.title')}
      </h2>
      <p className="text-sm text-muted-foreground">{t('optimizer.description')}</p>
      <div className="flex items-center justify-between gap-4">
        <span className="text-sm font-medium">{t('optimizer.enabled')}</span>
        <Switch checked={enabled} onCheckedChange={(checked) => { setEnabled(checked); persistBool(SettingKey.OptimizerEnabled, checked); }} />
      </div>
      <div className="flex items-center justify-between gap-4">
        <span className="text-sm font-medium">{t('optimizer.thinking')}</span>
        <Switch checked={thinking} disabled={!enabled} onCheckedChange={(checked) => { setThinking(checked); persistBool(SettingKey.OptimizerThinking, checked); }} />
      </div>
      <div className="flex items-center justify-between gap-4">
        <span className="text-sm font-medium">{t('optimizer.cacheInjection')}</span>
        <Switch checked={cacheInjection} disabled={!enabled} onCheckedChange={(checked) => { setCacheInjection(checked); persistBool(SettingKey.OptimizerCacheInjection, checked); }} />
      </div>
      <div className="flex items-center justify-between gap-4">
        <span className="text-sm font-medium">{t('optimizer.cacheTtl')}</span>
        <Select value={cacheTTL} onValueChange={(value) => { setCacheTTL(value); persistString(SettingKey.OptimizerCacheTtl, value); }} disabled={!enabled || !cacheInjection}>
          <SelectTrigger className="w-32 rounded-xl"><SelectValue /></SelectTrigger>
          <SelectContent>
            <SelectItem value="5m">5m</SelectItem>
            <SelectItem value="1h">1h</SelectItem>
          </SelectContent>
        </Select>
      </div>
    </div>
  );
}
