"use client";

import * as React from "react";

import {
  Loader2Icon,
  PlugZapIcon,
  PlusIcon,
  RotateCcwIcon,
  SaveIcon,
  StarIcon,
  Trash2Icon,
  ZapIcon,
} from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Separator } from "@/components/ui/separator";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Switch } from "@/components/ui/switch";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { api } from "@/lib/api";
import { useLocale } from "@/lib/i18n/locale-provider";
import type { MessageKey } from "@/lib/i18n/messages";
import type { LLMPoolMember, LLMPoolStatus, LLMProfile, LLMRetryOverride } from "@/lib/types";
import { cn } from "@/lib/utils";

import { ProfileRetryFields, RetryPolicyPanel, ZERO_OVERRIDE } from "./_components/retry";

const NONE = "none";
const fromStore = (v?: string) => (v ? v : NONE);
const toStore = (v: string) => (v === NONE ? "" : v);
const THINKING_TYPES: { value: string; labelKey: MessageKey }[] = [
  { value: NONE, labelKey: "llm.profile.doNotSend" },
  { value: "disabled", labelKey: "llm.profile.disabled" },
  { value: "enabled", labelKey: "llm.profile.enable" },
];
const MAX_TOKENS_FIELDS: { value: string; label: string }[] = [
  { value: NONE, label: "max_tokens (Default)" },
  { value: "max_completion_tokens", label: "max_completion_tokens" },
];
const EFFORT_LEVELS: { value: string; labelKey: MessageKey }[] = [
  { value: NONE, labelKey: "llm.profile.doNotSend" },
  { value: "low", labelKey: "llm.profile.effort.low" },
  { value: "medium", labelKey: "llm.profile.effort.medium" },
  { value: "high", labelKey: "llm.profile.effort.high" },
  { value: "xhigh", labelKey: "llm.profile.effort.xhigh" },
  { value: "max", labelKey: "llm.profile.effort.max" },
];

function cooldownText(secs: number) {
  if (secs <= 0) return "";
  if (secs < 60) return `${secs}s`;
  return `${Math.ceil(secs / 60)}min`;
}

type Health = { label: string; cls: string; hint?: string };
type Translator = ReturnType<typeof useLocale>["t"];
function healthOf(p: LLMProfile, m: LLMPoolMember | undefined, t: Translator): Health {
  if (m?.state === "tripped") {
    return {
      label: m.cooldown_secs > 0
        ? t("llm.health.circuitTrippedCooldown", { cooldown: cooldownText(m.cooldown_secs) })
        : t("llm.health.circuitTripped"),
      cls: "border-destructive/50 text-destructive",
      hint: m.last_error,
    };
  }
  if (m?.state === "degraded") {
    return {
      label: t("llm.health.error", { count: m.fails }),
      cls: "border-amber-500/50 text-amber-600 dark:text-amber-400",
      hint: m.last_error,
    };
  }
  return { label: t("llm.health.normal"), cls: "border-emerald-500/50 text-emerald-600 dark:text-emerald-400" };
}

// ─────────────────────────────────────────────────────────────────────────────
// ─────────────────────────────────────────────────────────────────────────────

function PoolSheet({
  open,
  onOpenChange,
  pool,
  onReload,
}: {
  open: boolean;
  onOpenChange: (o: boolean) => void;
  pool: LLMPoolStatus | null;
  onReload: () => Promise<void>;
}) {
  const { t } = useLocale();
  const [busy, setBusy] = React.useState(false);

  React.useEffect(() => {
    if (!open || !pool?.enabled || !pool.chain.some((m) => m.state !== "ok")) return;
    const timer = setInterval(() => void onReload(), 10_000);
    return () => clearInterval(timer);
  }, [open, pool, onReload]);

  async function toggle(patch: { llm_pool_enabled?: boolean; llm_pool_bind_fallback?: boolean }) {
    if (busy) return;
    setBusy(true);
    try {
      await api.setSettings(patch);
      await onReload();
      if (patch.llm_pool_enabled !== undefined) {
        toast.success(patch.llm_pool_enabled ? t("llm.pool.enabledToast") : t("llm.pool.disabledToast"));
      } else {
        toast.success(t("llm.pool.updatedToast"));
      }
    } catch (e) {
      toast.error(t("llm.pool.settingFailed", { error: (e as Error).message }));
    } finally {
      setBusy(false);
    }
  }

  async function recover(id?: string) {
    try {
      await api.resetLLMPool(id);
      await onReload();
      toast.success(id ? t("llm.pool.restoredOne") : t("llm.pool.restoredAll"));
    } catch (e) {
      toast.error(t("llm.pool.restoreFailed", { error: (e as Error).message }));
    }
  }

  const enabled = pool?.enabled ?? false;
  const chain = pool?.chain ?? [];
  const inChain = chain.filter((m) => m.active || !m.excluded);
  const tripped = chain.filter((m) => m.state === "tripped");

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent side="right" className="flex flex-col gap-0 p-0 data-[side=right]:sm:max-w-lg">
        <SheetHeader className="px-4">
          <SheetTitle className="flex items-center gap-2">
            <ZapIcon className="size-4" /> {t("llm.pool.title")}
          </SheetTitle>
          <SheetDescription>
            {t("llm.pool.description")}
          </SheetDescription>
        </SheetHeader>

        <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-4 pb-6">
          <div className="flex items-center justify-between gap-4 rounded-lg border p-3">
            <div className="grid gap-0.5">
              <Label className="text-sm">{t("llm.pool.enable")}</Label>
              <p className="text-muted-foreground text-xs">{t("llm.pool.enableHelp")}</p>
            </div>
            <Switch
              checked={enabled}
              disabled={busy}
              onCheckedChange={(v) => void toggle({ llm_pool_enabled: v })}
              aria-label={t("llm.pool.toggleAria")}
            />
          </div>

          {enabled && (
            <>
              <div className="flex items-center justify-between gap-4 rounded-lg border p-3">
                <div className="grid gap-0.5">
                  <Label className="text-sm">{t("llm.pool.bindFallback")}</Label>
                  <p className="text-muted-foreground text-xs">{t("llm.pool.bindFallbackHelp")}</p>
                </div>
                <Switch
                  checked={pool?.bind_fallback ?? false}
                  disabled={busy}
                  onCheckedChange={(v) => void toggle({ llm_pool_bind_fallback: v })}
                  aria-label={t("llm.pool.bindFallbackAria")}
                />
              </div>

              <Separator />

              <div className="grid gap-2">
                <div className="flex items-center justify-between">
                  <Label className="text-sm">{t("llm.pool.order")}</Label>
                  {tripped.length > 0 && (
                    <Button size="sm" variant="ghost" onClick={() => void recover()}>
                      <RotateCcwIcon /> {t("llm.pool.restoreAll")}
                    </Button>
                  )}
                </div>
                {inChain.length < 2 && (
                  <p className="text-muted-foreground text-xs">
                    {t("llm.pool.insufficient", { count: inChain.length })}
                  </p>
                )}
                {chain.map((m) => {
                  const excluded = m.excluded && !m.active;
                  const order = excluded ? null : inChain.findIndex((x) => x.profile_id === m.profile_id) + 1;
                  return (
                    <div
                      key={m.profile_id}
                      className={cn(
                        "grid gap-1 rounded-lg border p-2.5 text-sm",
                        excluded && "opacity-55",
                        m.state === "tripped" && "border-destructive/40",
                      )}
                    >
                      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                        <span className="w-5 shrink-0 text-center font-mono text-muted-foreground text-xs">
                          {order ?? "—"}
                        </span>
                        <span className="font-medium">{m.name}</span>
                        {m.active && (
                          <Badge variant="outline" className="border-amber-400/50 text-amber-500">
                            {t("llm.pool.active")}
                          </Badge>
                        )}
                        {excluded && <Badge variant="outline">{t("llm.pool.excluded")}</Badge>}
                        <div className="ml-auto flex items-center gap-2">
                          {m.state === "tripped" && m.cooldown_secs > 0 && (
                            <span className="text-muted-foreground text-xs">{t("llm.pool.cooldown", { cooldown: cooldownText(m.cooldown_secs) })}</span>
                          )}
                          {m.state === "degraded" && (
                            <span className="text-muted-foreground text-xs">{t("llm.pool.consecutiveFailures", { count: m.fails })}</span>
                          )}
                          {m.state !== "ok" && (
                            <Button
                              size="icon"
                              variant="ghost"
                              className="size-7"
                              aria-label={t("llm.pool.restoreNow")}
                              title={t("llm.pool.restoreNowTitle")}
                              onClick={() => void recover(m.profile_id)}
                            >
                              <RotateCcwIcon className="size-3.5" />
                            </Button>
                          )}
                        </div>
                      </div>
                      <div className="flex flex-wrap items-center gap-x-3 pl-7 text-muted-foreground text-xs">
                        <code className="truncate font-mono">{m.model}</code>
                        {!m.active && <span>{t("llm.pool.priority", { priority: m.priority })}</span>}
                      </div>
                      {m.last_error && (
                        <p className="truncate pl-7 font-mono text-muted-foreground text-xs" title={m.last_error}>
                          {m.last_error}
                        </p>
                      )}
                    </div>
                  );
                })}
                {chain.length === 0 && (
                  <div className="rounded-lg border border-dashed p-4 text-center text-muted-foreground text-sm">
                    {t("llm.pool.empty")}
                  </div>
                )}
              </div>

              <div className="rounded-lg border border-dashed p-3 text-muted-foreground text-xs leading-relaxed">
                {t("llm.pool.explanation")}
              </div>
            </>
          )}
        </div>
      </SheetContent>
    </Sheet>
  );
}

// ─────────────────────────────────────────────────────────────────────────────
// ─────────────────────────────────────────────────────────────────────────────

function ProfileSheet({
  profile, open, onOpenChange, onSaved,
}: {
  profile: LLMProfile | null; open: boolean; onOpenChange: (o: boolean) => void; onSaved: (id: string) => void;
}) {
  const { t } = useLocale();
  const isNew = !profile;
  const [name, setName] = React.useState("");
  const [model, setModel] = React.useState("");
  const [gatewayModels, setGatewayModels] = React.useState<string[]>([]);
  const [rps, setRps] = React.useState("0");
  const [rpm, setRpm] = React.useState("0");
  const [cw, setCw] = React.useState("0");
  const [thinkingType, setThinkingType] = React.useState(NONE);
  const [effort, setEffort] = React.useState(NONE);
  const [priority, setPriority] = React.useState("0");
  const [poolExclude, setPoolExclude] = React.useState(false);
  const [streaming, setStreaming] = React.useState(true);
  const [maxTokens, setMaxTokens] = React.useState("0");
  const [maxTokensField, setMaxTokensField] = React.useState(NONE);
  const [sessionHeaderKey, setSessionHeaderKey] = React.useState("");
  const [retry, setRetry] = React.useState<LLMRetryOverride>(ZERO_OVERRIDE);
  const [testing, setTesting] = React.useState(false);
  const [saving, setSaving] = React.useState(false);

  React.useEffect(() => {
    if (!open) return;
    setName(profile?.name ?? "");
    setModel(profile?.model ?? "");
    void api.llmGatewayModels().then((models) => {
      if (models.length > 0) {
        setGatewayModels(models);
        setModel((current) => models.includes(current) ? current : models[0]);
      }
    }).catch(() => undefined);
    setRps(String(profile?.rate_per_second ?? 0)); setRpm(String(profile?.rate_per_minute ?? 0));
    setCw(String(profile?.context_window_k ?? 0)); setThinkingType(fromStore(profile?.thinking_type));
    setEffort(fromStore(profile?.reasoning_effort)); setPriority(String(profile?.priority ?? 0));
    setPoolExclude(profile?.pool_exclude ?? false); setStreaming(profile?.streaming ?? true);
    setMaxTokens(String(profile?.max_tokens ?? 0)); setMaxTokensField(fromStore(profile?.max_tokens_field));
    setSessionHeaderKey(profile?.session_header_key ?? ""); setRetry(profile?.retry ?? ZERO_OVERRIDE);
  }, [open, profile]);

  async function testConnection() {
    if (testing) return;
    setTesting(true);
    try {
      const r = await api.testLLM({ model, thinking_type: toStore(thinkingType), reasoning_effort: toStore(effort), streaming, session_header_key: sessionHeaderKey.trim() });
      if (r.ok) toast.success(t("llm.profile.testSuccess", { latency: r.latency_ms ?? "?" }), {
        description: r.reply ? t("llm.profile.reply", { reply: r.reply }) : undefined,
      });
      else toast.error(t("llm.profile.testFailed", { error: r.error ?? t("common.unknown") }));
    } catch (e) { toast.error(t("llm.profile.testError", { error: (e as Error).message })); } finally { setTesting(false); }
  }

  async function save() {
    if (!name.trim()) { toast.error(t("llm.profile.nameRequired")); return; }
    if (!model) { toast.error(t("llm.profile.noRoute")); return; }
    if (saving) return;
    setSaving(true);
    try {
      const { id } = await api.saveLLMProfile({
        ...(profile ? { id: Number(profile.id) } : {}), name: name.trim(), model,
        rate_per_second: Number(rps) || 0, rate_per_minute: Number(rpm) || 0,
        context_window_k: Number(cw) || 0, thinking_type: toStore(thinkingType),
        reasoning_effort: toStore(effort), priority: Number(priority) || 0,
        pool_exclude: poolExclude, streaming, max_tokens: Math.max(0, Number(maxTokens) || 0),
        max_tokens_field: toStore(maxTokensField), session_header_key: sessionHeaderKey.trim(), retry,
      });
      toast.success(isNew ? t("llm.profile.created", { name: name.trim() }) : t("llm.profile.saved"));
      onSaved(String(id)); onOpenChange(false);
    } catch (e) { toast.error(t("llm.profile.saveFailed", { error: (e as Error).message })); } finally { setSaving(false); }
  }

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent side="right" className="flex flex-col gap-0 p-0 data-[side=right]:min-w-[420px] data-[side=right]:sm:max-w-xl">
        <SheetHeader className="px-4">
          <SheetTitle>{isNew ? t("llm.profile.createTitle") : t("llm.profile.editTitle", { name: profile?.name ?? "" })}</SheetTitle>
          <SheetDescription>{t("llm.profile.description")}</SheetDescription>
        </SheetHeader>
        <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-4 pb-4">
          <div className="grid gap-2 rounded-lg border bg-muted/30 p-3 text-sm">
            <Label>{t("llm.profile.route")}</Label>
            <Select value={model} onValueChange={setModel}>
              <SelectTrigger><SelectValue /></SelectTrigger>
              <SelectContent>{gatewayModels.map((route) => <SelectItem key={route} value={route}>{route}</SelectItem>)}</SelectContent>
            </Select>
            <p className="text-muted-foreground text-xs">{t("llm.profile.routeHelp")}</p>
          </div>
          <div className="grid gap-2"><Label htmlFor="p-name">{t("llm.profile.name")}</Label><Input id="p-name" placeholder={t("llm.profile.namePlaceholder")} value={name} onChange={(e) => setName(e.target.value)} /></div>
          <div className="grid gap-4 sm:grid-cols-3">
            <div className="grid gap-2"><Label htmlFor="p-rps">{t("llm.profile.requestsSecond")}</Label><Input id="p-rps" type="number" min={0} value={rps} onChange={(e) => setRps(e.target.value)} /></div>
            <div className="grid gap-2"><Label htmlFor="p-rpm">{t("llm.profile.requestsMinute")}</Label><Input id="p-rpm" type="number" min={0} value={rpm} onChange={(e) => setRpm(e.target.value)} /></div>
            <div className="grid gap-2"><Label htmlFor="p-cw">{t("llm.profile.contextWindow")}</Label><Input id="p-cw" type="number" min={0} max={1000} value={cw} onChange={(e) => setCw(e.target.value)} /></div>
          </div>
          <p className="text-muted-foreground text-xs">{t("llm.profile.zeroHelp")}</p>
          <div className="grid gap-3 rounded-lg border p-3">
            <div className="flex items-center justify-between gap-4"><div><Label htmlFor="p-priority">{t("llm.profile.failoverPriority")}</Label><p className="text-muted-foreground text-xs">{t("llm.profile.failoverPriorityHelp")}</p></div><Input id="p-priority" type="number" className="w-24" value={priority} onChange={(e) => setPriority(e.target.value)} /></div>
            <div className="flex items-center justify-between gap-4 border-t pt-3"><div><Label>{t("llm.profile.exclude")}</Label><p className="text-muted-foreground text-xs">{t("llm.profile.excludeHelp")}</p></div><Switch checked={poolExclude} onCheckedChange={setPoolExclude} /></div>
            <div className="flex items-center justify-between gap-4 border-t pt-3"><div><Label>{t("llm.profile.streaming")}</Label><p className="text-muted-foreground text-xs">{t("llm.profile.streamingHelp")}</p></div><Switch checked={streaming} onCheckedChange={setStreaming} /></div>
          </div>
          <div className="grid gap-3 rounded-lg border p-3">
            <div className="flex items-center justify-between gap-4"><div><Label htmlFor="p-max-tokens">{t("llm.profile.outputLimit")}</Label><p className="text-muted-foreground text-xs">{t("llm.profile.outputLimitHelp")}</p></div><Input id="p-max-tokens" type="number" min={0} className="w-28" value={maxTokens} onChange={(e) => setMaxTokens(e.target.value)} /></div>
            <div className="flex items-center justify-between gap-4 border-t pt-3"><Label>{t("llm.profile.limitField")}</Label><Select value={maxTokensField} onValueChange={setMaxTokensField}><SelectTrigger className="w-56"><SelectValue /></SelectTrigger><SelectContent>{MAX_TOKENS_FIELDS.map((o) => <SelectItem key={o.value} value={o.value}>{o.label}</SelectItem>)}</SelectContent></Select></div>
          </div>
          <div className="grid gap-3 rounded-lg border p-3">
            <div className="flex items-center justify-between gap-4"><div><Label>{t("llm.profile.reasoningToggle")}</Label><p className="text-muted-foreground text-xs">{t("llm.profile.reasoningToggleHelp")}</p></div><Select value={thinkingType} onValueChange={setThinkingType}><SelectTrigger className="w-36"><SelectValue /></SelectTrigger><SelectContent>{THINKING_TYPES.map((o) => <SelectItem key={o.value} value={o.value}>{t(o.labelKey)}</SelectItem>)}</SelectContent></Select></div>
            <div className="flex items-center justify-between gap-4 border-t pt-3"><Label>{t("llm.profile.reasoningEffort")}</Label><Select value={effort} onValueChange={setEffort}><SelectTrigger className="w-36"><SelectValue /></SelectTrigger><SelectContent>{EFFORT_LEVELS.map((o) => <SelectItem key={o.value} value={o.value}>{t(o.labelKey)}</SelectItem>)}</SelectContent></Select></div>
          </div>
          <div className="grid gap-2"><Label htmlFor="p-session-header">{t("llm.profile.sessionHeader")}</Label><Input id="p-session-header" className="font-mono" placeholder="x-session-id" value={sessionHeaderKey} onChange={(e) => setSessionHeaderKey(e.target.value)} /></div>
          <ProfileRetryFields value={retry} onChange={setRetry} />
        </div>
        <div className="flex gap-2 border-t px-4 py-3">
          <Button variant="outline" onClick={testConnection} disabled={testing}>{testing ? <Loader2Icon className="animate-spin" /> : <PlugZapIcon />}{testing ? t("llm.profile.testing") : t("llm.profile.test")}</Button>
          <Button onClick={save} disabled={saving} className="flex-1">{saving ? <Loader2Icon className="animate-spin" /> : isNew ? <PlusIcon /> : <SaveIcon />}{isNew ? t("llm.profile.createAction") : t("common.save")}</Button>
        </div>
      </SheetContent>
    </Sheet>
  );
}

// ─────────────────────────────────────────────────────────────────────────────

// ─────────────────────────────────────────────────────────────────────────────

export default function LLMPage() {
  const { t } = useLocale();
  const [profiles, setProfiles] = React.useState<LLMProfile[]>([]);
  const [pool, setPool] = React.useState<LLMPoolStatus | null>(null);
  const [poolOpen, setPoolOpen] = React.useState(false);
  const [editOpen, setEditOpen] = React.useState(false);
  const [editing, setEditing] = React.useState<LLMProfile | null>(null);
  const openEditor = React.useCallback((p: LLMProfile | null) => {
    setEditing(p);
    setEditOpen(true);
  }, []);

  const loadPool = React.useCallback(async () => {
    try {
      setPool(await api.llmPool());
    } catch {
      /* ignore */
    }
  }, []);

  const load = React.useCallback(async () => {
    try {
      setProfiles(await api.llmProfiles());
    } catch {
      /* ignore */
    }
    await loadPool();
  }, [loadPool]);

  React.useEffect(() => {
    void load();
  }, [load]);

  const health = React.useMemo(() => {
    const m = new Map<string, LLMPoolMember>();
    for (const c of pool?.chain ?? []) m.set(c.profile_id, c);
    return m;
  }, [pool]);

  async function activate(id: string, name: string) {
    try {
      await api.activateLLMProfile(id);
      toast.success(t("llm.profile.activatedToast", { name }));
      await load();
    } catch (e) {
      toast.error(t("llm.profile.activationFailed", { error: (e as Error).message }));
    }
  }

  async function remove(p: LLMProfile) {
    if (p.is_default) {
      toast.error(t("llm.profile.deleteActiveError"));
      return;
    }
    try {
      await api.deleteLLMProfile(p.id);
      toast.success(t("llm.profile.deletedToast", { name: p.name }));
      await load();
    } catch (e) {
      toast.error(t("llm.profile.deleteFailed", { error: (e as Error).message }));
    }
  }

  const poolOn = pool?.enabled ?? false;

  return (
    <div className="flex flex-1 flex-col gap-4 md:gap-6">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="font-semibold text-xl tracking-tight">LLM</h1>
          <p className="text-muted-foreground text-sm">
            {t("llm.description")}
          </p>
        </div>
        <div className="flex items-center gap-2">
          <Button size="sm" variant="outline" onClick={() => setPoolOpen(true)}>
            <ZapIcon /> {t("llm.polling")}
            {poolOn && (
              <Badge variant="outline" className="ml-1 border-emerald-500/50 text-emerald-600 dark:text-emerald-400">
                {t("llm.enabled")}
              </Badge>
            )}
          </Button>
          <Button size="sm" variant="outline" onClick={() => openEditor(null)}>
            <PlusIcon /> {t("llm.create")}
          </Button>
        </div>
      </div>

      <Tabs defaultValue="profiles" className="flex-1">
        <TabsList>
          <TabsTrigger value="profiles">{t("llm.modelConfiguration")}</TabsTrigger>
          <TabsTrigger value="retry">{t("llm.retryBackoff")}</TabsTrigger>
        </TabsList>

        <TabsContent value="profiles" className="mt-4">
          <div className="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
            {profiles.map((p) => {
              const h = healthOf(p, health.get(p.id), t);
              return (
                <Card
                  key={p.id}
                  role="button"
                  tabIndex={0}
                  onClick={() => openEditor(p)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter" || e.key === " ") {
                      e.preventDefault();
                      openEditor(p);
                    }
                  }}
                  className={cn(
                    "cursor-pointer gap-0 py-4 outline-none transition-colors hover:border-foreground/30",
                    p.is_default && "border-amber-400/50 bg-amber-400/5",
                  )}
                >
                  <CardContent className="grid gap-2 px-4">
                    <div className="flex items-start gap-2">
                      <StarIcon
                        className={cn(
                          "mt-0.5 size-4 shrink-0",
                          p.is_default ? "fill-amber-400 text-amber-400" : "text-muted-foreground",
                        )}
                      />
                      <div className="min-w-0 flex-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <span className="truncate font-medium text-sm">{p.name}</span>
                          <Badge variant="outline">LiteLLM</Badge>
                          <Badge variant="outline" className={cn("ml-auto", h.cls)} title={h.hint}>
                            {h.label}
                          </Badge>
                        </div>
                        <code className="mt-1 block truncate font-mono text-muted-foreground text-xs">{p.model}</code>
                      </div>
                    </div>

                    <div className="flex flex-wrap gap-x-3 gap-y-0.5 pl-6 text-muted-foreground text-xs">
                      <span>
                        {p.rate_per_second}/s · {p.rate_per_minute}/min
                      </span>
                      {p.reasoning_effort && (
                        <span>{t("llm.profile.reasoning", { effort: p.reasoning_effort === "off" ? t("llm.profile.off") : p.reasoning_effort })}</span>
                      )}
                      {poolOn &&
                        !p.is_default &&
                        (p.pool_exclude ? <span>{t("llm.profile.notPolling")}</span> : <span>{t("llm.pool.priority", { priority: p.priority ?? 0 })}</span>)}
                    </div>

                    <div className="mt-1 flex gap-2">
                      <Button
                        size="sm"
                        variant="outline"
                        className="flex-1"
                        disabled={p.is_default}
                        onClick={(e) => {
                          e.stopPropagation();
                          void activate(p.id, p.name);
                        }}
                      >
                        {p.is_default ? t("llm.profile.activated") : t("llm.profile.setActive")}
                      </Button>
                      <Button
                        size="icon"
                        variant="outline"
                        aria-label={t("llm.profile.deleteAria")}
                        onClick={(e) => {
                          e.stopPropagation();
                          void remove(p);
                        }}
                      >
                        <Trash2Icon className="text-destructive" />
                      </Button>
                    </div>
                  </CardContent>
                </Card>
              );
            })}
            {profiles.length === 0 && (
              <div className="col-span-full rounded-lg border border-dashed p-10 text-center text-muted-foreground text-sm">
                {t("llm.profile.empty")}
              </div>
            )}
          </div>
        </TabsContent>

        <TabsContent value="retry" className="mt-4">
          <RetryPolicyPanel />
        </TabsContent>
      </Tabs>

      <ProfileSheet profile={editing} open={editOpen} onOpenChange={setEditOpen} onSaved={() => void load()} />
      <PoolSheet open={poolOpen} onOpenChange={setPoolOpen} pool={pool} onReload={loadPool} />
    </div>
  );
}
