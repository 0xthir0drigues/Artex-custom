"use client";

//
//

import * as React from "react";

import { Loader2Icon, SaveIcon } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { api } from "@/lib/api";
import { useLocale } from "@/lib/i18n/locale-provider";
import type { MessageKey } from "@/lib/i18n/messages";
import type { LLMRetryOverride, LLMRetryPolicy, LLMRetryRule } from "@/lib/types";

export const ZERO_RULE: LLMRetryRule = { attempts: 0, interval_ms: 0 };
export const ZERO_OVERRIDE: LLMRetryOverride = {
  connect: ZERO_RULE,
  empty: ZERO_RULE,
  stream: ZERO_RULE,
};
const ZERO_POLICY: LLMRetryPolicy = {
  ...ZERO_OVERRIDE,
  breaker: ZERO_RULE,
  intent: ZERO_RULE,
};

type LayerMeta = {
  title: MessageKey;
  where: MessageKey;
  trigger: MessageKey;
  skips?: MessageKey;
  desc: MessageKey;
  attemptsLabel: MessageKey;
  defAttempts: number;
  defInterval: MessageKey;
  offHint: MessageKey;
};

export const RETRY_LAYERS = {
  connect: {
    title: "llm.retry.connect.title",
    where: "llm.retry.connect.where",
    trigger: "llm.retry.connect.trigger",
    skips: "llm.retry.connect.skips",
    desc: "llm.retry.connect.description",
    attemptsLabel: "llm.retry.connect.attempts",
    defAttempts: 3,
    defInterval: "llm.retry.connect.defaultInterval",
    offHint: "llm.retry.connect.offHint",
  },
  empty: {
    title: "llm.retry.empty.title",
    where: "llm.retry.empty.where",
    trigger: "llm.retry.empty.trigger",
    skips: "llm.retry.empty.skips",
    desc: "llm.retry.empty.description",
    attemptsLabel: "llm.retry.empty.attempts",
    defAttempts: 2,
    defInterval: "llm.retry.empty.defaultInterval",
    offHint: "llm.retry.empty.offHint",
  },
  stream: {
    title: "llm.retry.stream.title",
    where: "llm.retry.stream.where",
    trigger: "llm.retry.stream.trigger",
    skips: "llm.retry.stream.skips",
    desc: "llm.retry.stream.description",
    attemptsLabel: "llm.retry.stream.attempts",
    defAttempts: 2,
    defInterval: "llm.retry.stream.defaultInterval",
    offHint: "llm.retry.stream.offHint",
  },
  breaker: {
    title: "llm.retry.breaker.title",
    where: "llm.retry.breaker.where",
    trigger: "llm.retry.breaker.trigger",
    skips: "llm.retry.breaker.skips",
    desc: "llm.retry.breaker.description",
    attemptsLabel: "llm.retry.breaker.attempts",
    defAttempts: 3,
    defInterval: "llm.retry.breaker.defaultInterval",
    offHint: "llm.retry.breaker.offHint",
  },
  intent: {
    title: "llm.retry.intent.title",
    where: "llm.retry.intent.where",
    trigger: "llm.retry.intent.trigger",
    skips: "llm.retry.intent.skips",
    desc: "llm.retry.intent.description",
    attemptsLabel: "llm.retry.intent.attempts",
    defAttempts: 2,
    defInterval: "llm.retry.intent.defaultInterval",
    offHint: "llm.retry.intent.offHint",
  },
} satisfies Record<string, LayerMeta>;

type LayerKey = keyof typeof RETRY_LAYERS;

function humanMs(ms: number) {
  if (!Number.isFinite(ms) || ms <= 0) return "";
  if (ms < 1000) return `${ms}ms`;
  if (ms < 60_000) return `${Number((ms / 1000).toFixed(2))}s`;
  return `${Number((ms / 60_000).toFixed(2))}min`;
}

function NumField({
  id,
  value,
  onChange,
  placeholder,
  min,
}: {
  id: string;
  value: number;
  onChange: (n: number) => void;
  placeholder: string;
  min: number;
}) {
  const [text, setText] = React.useState(value === 0 ? "" : String(value));
  React.useEffect(() => {
    const incoming = value === 0 ? "" : String(value);
    setText((cur) => (Number(cur || 0) === value ? cur : incoming));
  }, [value]);
  return (
    <Input
      id={id}
      type="number"
      min={min}
      className="w-28 shrink-0"
      value={text}
      placeholder={placeholder}
      onChange={(e) => {
        setText(e.target.value);
        const n = Number(e.target.value);
        onChange(e.target.value.trim() === "" || !Number.isFinite(n) ? 0 : Math.trunc(n));
      }}
    />
  );
}

export function RetryRuleFields({
  layer,
  idPrefix,
  value,
  onChange,
  compact,
}: {
  layer: LayerKey;
  idPrefix: string;
  value: LLMRetryRule;
  onChange: (r: LLMRetryRule) => void;
  compact?: boolean;
}) {
  const { t } = useLocale();
  const meta = RETRY_LAYERS[layer];
  const human = humanMs(value.interval_ms);
  return (
    <div className={compact ? "grid gap-2" : "grid gap-3 rounded-lg border p-3"}>
      <div className="grid gap-0.5">
        <div className="flex flex-wrap items-baseline gap-2">
          <Label className="text-sm">{t(meta.title)}</Label>
          <span className="text-muted-foreground text-xs">{t(meta.where)}</span>
        </div>
        <p className="text-muted-foreground text-xs">
          <span className="font-medium text-foreground">{t("llm.retry.trigger")}</span>: {t(meta.trigger)}
        </p>
        {!compact && meta.skips && (
          <p className="text-muted-foreground text-xs">
            <span className="font-medium text-foreground">{t("llm.retry.skipLayer")}</span>: {t(meta.skips)}
          </p>
        )}
        {!compact && <p className="text-muted-foreground text-xs">{t(meta.desc)}</p>}
      </div>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <div className="flex items-center gap-2">
          <Label htmlFor={`${idPrefix}-${layer}-n`} className="text-muted-foreground text-xs">
            {t(meta.attemptsLabel)}
          </Label>
          <NumField
            id={`${idPrefix}-${layer}-n`}
            min={-1}
            value={value.attempts}
            placeholder={t("llm.retry.defaultAttempts", { count: meta.defAttempts })}
            onChange={(n) => onChange({ ...value, attempts: n })}
          />
        </div>
        <div className="flex items-center gap-2">
          <Label htmlFor={`${idPrefix}-${layer}-ms`} className="text-muted-foreground text-xs">
            {t("llm.retry.intervalMs")}
          </Label>
          <NumField
            id={`${idPrefix}-${layer}-ms`}
            min={0}
            value={value.interval_ms}
            placeholder={t("llm.retry.defaultBackoff")}
            onChange={(n) => onChange({ ...value, interval_ms: n })}
          />
          <span className="text-muted-foreground text-xs">
            {human ? t("llm.retry.fixed", { duration: human }) : t(meta.defInterval)}
          </span>
        </div>
      </div>
      {!compact && <p className="text-muted-foreground text-xs">{t("llm.retry.blankDefault", { hint: t(meta.offHint) })}</p>}
    </div>
  );
}

export function ProfileRetryFields({
  value,
  onChange,
}: {
  value: LLMRetryOverride;
  onChange: (o: LLMRetryOverride) => void;
}) {
  const { t } = useLocale();
  return (
    <div className="grid gap-3 rounded-lg border p-3">
      <div className="grid gap-0.5">
        <Label className="text-sm">{t("llm.retry.override")}</Label>
        <p className="text-muted-foreground text-xs">{t("llm.retry.overrideHelp")}</p>
      </div>
      {(["connect", "empty", "stream"] as const).map((k) => (
        <div key={k} className="border-t pt-3 first:border-t-0 first:pt-0">
          <RetryRuleFields
            compact
            layer={k}
            idPrefix="pf"
            value={value[k]}
            onChange={(r) => onChange({ ...value, [k]: r })}
          />
        </div>
      ))}
    </div>
  );
}

export function RetryPolicyPanel() {
  const { t } = useLocale();
  const [policy, setPolicy] = React.useState<LLMRetryPolicy>(ZERO_POLICY);
  const [loading, setLoading] = React.useState(true);
  const [saving, setSaving] = React.useState(false);

  const load = React.useCallback(async () => {
    setLoading(true);
    try {
      const p = await api.llmRetryPolicy();
      setPolicy({ ...ZERO_POLICY, ...p });
    } catch (e) {
      toast.error(t("llm.retry.readFailed", { error: (e as Error).message }));
    } finally {
      setLoading(false);
    }
  }, [t]);

  React.useEffect(() => {
    void load();
  }, [load]);

  async function save() {
    if (saving) return;
    setSaving(true);
    try {
      const saved = await api.saveLLMRetryPolicy(policy);
      setPolicy({ ...ZERO_POLICY, ...saved });
      toast.success(t("llm.retry.saved"));
    } catch (e) {
      toast.error(t("llm.retry.saveFailed", { error: (e as Error).message }));
    } finally {
      setSaving(false);
    }
  }

  const set = (k: LayerKey) => (r: LLMRetryRule) => setPolicy((p) => ({ ...p, [k]: r }));

  if (loading) {
    return (
      <div className="flex items-center gap-2 rounded-lg border border-dashed p-10 text-muted-foreground text-sm">
        <Loader2Icon className="size-4 animate-spin" /> {t("llm.retry.loading")}
      </div>
    );
  }

  return (
    <div className="grid gap-4">
      <div className="rounded-lg border bg-muted/30 p-3 text-muted-foreground text-xs leading-relaxed">
        {t("llm.retry.overviewLead")} <span className="text-foreground">{t("llm.retry.overviewChain")}</span>. {t("llm.retry.overviewTail")}
      </div>

      <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
        {(Object.keys(RETRY_LAYERS) as LayerKey[]).map((k) => (
          <RetryRuleFields key={k} layer={k} idPrefix="gl" value={policy[k]} onChange={set(k)} />
        ))}
      </div>

      <div className="flex gap-2">
        <Button onClick={save} disabled={saving}>
          {saving ? <Loader2Icon className="animate-spin" /> : <SaveIcon />}
          {t("common.save")}
        </Button>
        <Button variant="outline" onClick={() => setPolicy(ZERO_POLICY)} disabled={saving}>
          {t("llm.retry.restoreDefaults")}
        </Button>
      </div>
    </div>
  );
}
