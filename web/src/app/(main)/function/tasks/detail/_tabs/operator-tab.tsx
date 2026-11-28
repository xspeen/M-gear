"use client";

import * as React from "react";

import {
  ArrowUpCircleIcon,
  BrainCircuitIcon,
  CrosshairIcon,
  InboxIcon,
  RadarIcon,
  SendIcon,
  ShieldAlertIcon,
  ShieldOffIcon,
  SignpostIcon,
  Trash2Icon,
} from "lucide-react";
import { toast } from "sonner";

import { StatusBadge } from "@/components/status-badge";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Spinner } from "@/components/ui/spinner";
import { Textarea } from "@/components/ui/textarea";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { intlLocale, t } from "@/i18n";
import { api } from "@/lib/api";
import { setVisibleInterval } from "@/lib/polling";
import type { Activity, Finding, Hypothesis, QuarantineEntry, SteeringEntry, TaskNode, TrafficExchange } from "@/lib/types";
import { cn } from "@/lib/utils";

// The operator console (3C / 3D): three panes over one task — what is queued and
// what the operator just injected, what the workers are doing right now, and what
// has been proven. The left pane is the injection channel that skips the planner
// queue; the center and right panes are read-only so the operator can aim it.

const REFRESH_MS = 6000;

function fmtTime(ts: string): string {
  const d = new Date(ts);
  return Number.isNaN(d.getTime()) ? "" : d.toLocaleTimeString(intlLocale);
}

function Pane({
  title,
  icon,
  hint,
  children,
  className,
  bodyClassName,
}: {
  title: string;
  icon: React.ReactNode;
  hint?: string;
  children: React.ReactNode;
  className?: string;
  bodyClassName?: string;
}) {
  return (
    <section
      className={cn("flex min-h-0 flex-col overflow-hidden rounded-xl bg-card ring-1 ring-foreground/10", className)}
    >
      <header className="flex shrink-0 flex-col gap-0.5 border-b px-3 py-2.5">
        <h2 className="flex items-center gap-1.5 text-sm font-semibold">
          <span className="text-muted-foreground">{icon}</span>
          {title}
        </h2>
        {hint && <p className="text-muted-foreground text-xs">{hint}</p>}
      </header>
      <div className={cn("min-h-0 flex-1 overflow-y-auto", bodyClassName)}>{children}</div>
    </section>
  );
}

function Empty({ children }: { children: React.ReactNode }) {
  return <p className="px-3 py-6 text-center text-muted-foreground text-xs">{children}</p>;
}

// intentSummary pulls the human line out of the raw payload JSON the node DTO
// carries. Operator injections lead with their directive.
function intentSummary(n: TaskNode): string {
  if (!n.payload) return "";
  try {
    const p = JSON.parse(n.payload) as { summary?: string; operator_directive?: string; worker_type?: string };
    const s = p.operator_directive || p.summary || "";
    return p.worker_type ? `${p.worker_type} · ${s}` : s;
  } catch {
    return n.payload.slice(0, 200);
  }
}

export function OperatorTab({ taskId }: { taskId: string }) {
  const [intents, setIntents] = React.useState<TaskNode[]>([]);
  const [hypotheses, setHypotheses] = React.useState<Hypothesis[]>([]);
  const [activity, setActivity] = React.useState<Activity[]>([]);
  const [findings, setFindings] = React.useState<Finding[]>([]);
  const [traffic, setTraffic] = React.useState<TrafficExchange[]>([]);
  const [loading, setLoading] = React.useState(true);

  const [directive, setDirective] = React.useState("");
  const [priority, setPriority] = React.useState<string>("high");
  const [targetWorker, setTargetWorker] = React.useState("");
  const [injecting, setInjecting] = React.useState(false);

  // Guardrails (3E quarantine / 3F steering): the two direct operator levers
  // that are neither an injection nor a kill switch.
  const [quarantine, setQuarantine] = React.useState<QuarantineEntry[]>([]);
  const [steering, setSteering] = React.useState<SteeringEntry[]>([]);
  const [qHost, setQHost] = React.useState("");
  const [qReason, setQReason] = React.useState("");
  const [qTtl, setQTtl] = React.useState("600");
  const [steerText, setSteerText] = React.useState("");
  const [steerRounds, setSteerRounds] = React.useState("3");
  const [guardBusy, setGuardBusy] = React.useState(false);

  React.useEffect(() => {
    let cancelled = false;
    const refresh = async () => {
      const results = await Promise.allSettled([
        api.intents(taskId),
        api.taskHypotheses(taskId),
        api.activity(taskId, { limit: 80 }),
        api.findings(taskId),
        api.traffic(0, 30),
        api.operatorQuarantine(),
        api.operatorSteering(taskId),
      ]);
      if (cancelled) return;
      const [i, h, a, f, tr, q, st] = results;
      if (i.status === "fulfilled") setIntents(i.value);
      if (h.status === "fulfilled") setHypotheses(h.value);
      if (a.status === "fulfilled") setActivity(a.value.items);
      if (f.status === "fulfilled") setFindings(f.value);
      if (tr.status === "fulfilled") setTraffic(tr.value.exchanges ?? []);
      if (q.status === "fulfilled") setQuarantine(q.value);
      if (st.status === "fulfilled") setSteering(st.value);
      if (results.some((r) => r.status === "fulfilled")) setLoading(false);
    };
    void refresh();
    const stop = setVisibleInterval(() => void refresh(), REFRESH_MS);
    return () => {
      cancelled = true;
      stop();
    };
  }, [taskId]);

  async function inject() {
    const text = directive.trim();
    if (!text) {
      toast.error(t("Directive is required"));
      return;
    }
    setInjecting(true);
    try {
      const r = await api.operatorInject({
        directive: text,
        task_id: taskId,
        priority,
        target_worker: targetWorker.trim() || undefined,
      });
      toast.success(t("Injected intent #{id}", { id: r.intent_id }), {
        description: r.target_worker ? t("Addressed to {worker}", { worker: r.target_worker }) : undefined,
      });
      setDirective("");
      const [i, h] = await Promise.allSettled([api.intents(taskId), api.taskHypotheses(taskId)]);
      if (i.status === "fulfilled") setIntents(i.value);
      if (h.status === "fulfilled") setHypotheses(h.value);
    } catch (e) {
      toast.error(t("Injection failed: {error}", { error: (e as Error).message }));
    } finally {
      setInjecting(false);
    }
  }

  const openIntents = intents.filter((n) => n.state === "open" || n.state === "running");
  const falsified = hypotheses.filter((h) => h.status === "falsified");

  async function addQuarantine() {
    const host = qHost.trim();
    const ttl = Number.parseInt(qTtl, 10);
    if (!host) {
      toast.error(t("Host is required"));
      return;
    }
    if (!Number.isFinite(ttl) || ttl <= 0) {
      toast.error(t("TTL must be a positive number of seconds"));
      return;
    }
    setGuardBusy(true);
    try {
      await api.operatorQuarantineAdd({ host, reason: qReason.trim() || undefined, ttl_seconds: ttl });
      toast.success(t("Quarantined {host}", { host }), {
        description: t("Blocked at the target gate for every worker until it expires."),
      });
      setQHost("");
      setQReason("");
      const r = await api.operatorQuarantine();
      setQuarantine(r);
    } catch (e) {
      toast.error(t("Quarantine failed: {error}", { error: (e as Error).message }));
    } finally {
      setGuardBusy(false);
    }
  }

  async function removeQuarantine(host: string) {
    setGuardBusy(true);
    try {
      await api.operatorQuarantineRemove(host);
      toast.success(t("Lifted quarantine on {host}", { host }));
      setQuarantine((prev) => prev.filter((e) => e.host !== host));
    } catch (e) {
      toast.error(t("Quarantine failed: {error}", { error: (e as Error).message }));
    } finally {
      setGuardBusy(false);
    }
  }

  async function addSteering() {
    const text = steerText.trim();
    const rounds = Number.parseInt(steerRounds, 10);
    if (!text) {
      toast.error(t("Directive is required"));
      return;
    }
    setGuardBusy(true);
    try {
      const entry = await api.operatorSteer({
        directive: text,
        task_id: taskId,
        rounds: Number.isFinite(rounds) && rounds > 0 ? rounds : undefined,
      });
      toast.success(t("Steering queued for {rounds} round(s)", { rounds: entry.remaining_rounds }));
      setSteerText("");
      const r = await api.operatorSteering(taskId);
      setSteering(r);
    } catch (e) {
      toast.error(t("Steering failed: {error}", { error: (e as Error).message }));
    } finally {
      setGuardBusy(false);
    }
  }

  async function clearSteering(id: number) {
    setGuardBusy(true);
    try {
      await api.operatorSteerClear({ id });
      setSteering((prev) => prev.filter((s) => s.id !== id));
    } catch (e) {
      toast.error(t("Steering failed: {error}", { error: (e as Error).message }));
    } finally {
      setGuardBusy(false);
    }
  }

  return (
    <div className="grid min-h-[70vh] gap-4 lg:grid-cols-[24rem_minmax(0,1fr)_24rem]">
      {/* Pane 1 — the injection channel and the queue it joins. */}
      <Pane
        title={t("Queue & injection")}
        icon={<CrosshairIcon className="size-4" />}
        hint={t("Priority 9 intents skip the planner queue.")}
        className="max-h-[70vh]"
      >
        <div className="flex flex-col gap-2 border-b p-3">
          <Textarea
            value={directive}
            onChange={(e) => setDirective(e.target.value)}
            placeholder={t("Operator directive — what the worker must do now")}
            rows={3}
            maxLength={4000}
            className="resize-none"
          />
          <div className="flex flex-wrap items-center gap-2">
            <Select value={priority} onValueChange={setPriority}>
              <SelectTrigger size="sm" className="w-24" aria-label={t("Priority")}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="high">{t("High")}</SelectItem>
                <SelectItem value="normal">{t("Medium")}</SelectItem>
                <SelectItem value="low">{t("Low")}</SelectItem>
              </SelectContent>
            </Select>
            <Input
              value={targetWorker}
              onChange={(e) => setTargetWorker(e.target.value)}
              placeholder={t("worker (optional)")}
              className="h-7 flex-1 text-xs"
              aria-label={t("Target worker")}
            />
            <Button size="sm" onClick={() => void inject()} disabled={injecting || !directive.trim()}>
              {injecting ? <Spinner /> : <SendIcon data-icon="inline-start" />}
              {t("Inject")}
            </Button>
          </div>
          <p className="text-muted-foreground text-[11px]">
            {t("Leave the worker empty to let the next available one claim it.")}
          </p>
        </div>

        {/* Guardrails — the two direct levers that are neither an injection
            nor a kill switch: a TTL-bound no-go list (3E) and planner
            steering with a round budget (3F). */}
        <div className="flex items-center justify-between border-t px-3 pt-3 pb-1">
          <h3 className="flex items-center gap-1.5 font-medium text-xs">
            <ShieldOffIcon className="size-3.5" />
            {t("Target quarantine")}
          </h3>
          <Badge variant="outline" className="text-[10px]">
            {quarantine.length}
          </Badge>
        </div>
        <div className="flex flex-col gap-1.5 px-3 pb-2">
          <div className="flex gap-1.5">
            <Input
              value={qHost}
              onChange={(e) => setQHost(e.target.value)}
              placeholder={t("host or *.suffix")}
              className="h-7 flex-1 font-mono text-xs"
              aria-label={t("Quarantine host")}
            />
            <Input
              value={qTtl}
              onChange={(e) => setQTtl(e.target.value)}
              placeholder={t("seconds")}
              className="h-7 w-20 text-xs tabular-nums"
              aria-label={t("Quarantine TTL in seconds")}
              inputMode="numeric"
            />
            <Button size="sm" variant="destructive" onClick={() => void addQuarantine()} disabled={guardBusy}>
              {t("Block")}
            </Button>
          </div>
          <Input
            value={qReason}
            onChange={(e) => setQReason(e.target.value)}
            placeholder={t("reason (shown to the blocked worker)")}
            className="h-7 text-xs"
            aria-label={t("Quarantine reason")}
          />
          <p className="text-muted-foreground text-[11px]">
            {t("Enforced at the target gate for every worker; expires on its own.")}
          </p>
        </div>
        {quarantine.length === 0 ? (
          <Empty>{t("No hosts quarantined")}</Empty>
        ) : (
          <ul className="flex flex-col gap-1 px-2 pb-2">
            {quarantine.map((e) => (
              <li
                key={e.host}
                className="flex items-start gap-1.5 rounded-md border border-red-500/40 bg-red-500/5 px-2 py-1.5 text-xs"
              >
                <div className="min-w-0 flex-1">
                  <p className="truncate font-mono" title={e.host}>
                    {e.host}
                  </p>
                  {e.reason && <p className="mt-0.5 line-clamp-2 text-muted-foreground">{e.reason}</p>}
                  <p className="mt-0.5 text-muted-foreground text-[11px] tabular-nums">
                    {t("until {time}", { time: new Date(e.until).toLocaleTimeString(intlLocale) })}
                  </p>
                </div>
                <Button
                  size="sm"
                  variant="ghost"
                  className="size-6 shrink-0 text-muted-foreground"
                  onClick={() => void removeQuarantine(e.host)}
                  disabled={guardBusy}
                  aria-label={t("Lift quarantine on {host}", { host: e.host })}
                >
                  <Trash2Icon className="size-3.5" />
                </Button>
              </li>
            ))}
          </ul>
        )}

        <div className="flex items-center justify-between border-t px-3 pt-3 pb-1">
          <h3 className="flex items-center gap-1.5 font-medium text-xs">
            <SignpostIcon className="size-3.5" />
            {t("Planner steering")}
          </h3>
          <Badge variant="outline" className="text-[10px]">
            {steering.length}
          </Badge>
        </div>
        <div className="flex flex-col gap-1.5 px-3 pb-2">
          <Textarea
            value={steerText}
            onChange={(e) => setSteerText(e.target.value)}
            placeholder={t("Directive for the planner's next rounds")}
            rows={2}
            maxLength={4000}
            className="resize-none text-xs"
          />
          <div className="flex items-center gap-1.5">
            <Input
              value={steerRounds}
              onChange={(e) => setSteerRounds(e.target.value)}
              placeholder={t("rounds")}
              className="h-7 w-20 text-xs tabular-nums"
              aria-label={t("Steering rounds")}
              inputMode="numeric"
            />
            <Button size="sm" onClick={() => void addSteering()} disabled={guardBusy || !steerText.trim()}>
              {t("Steer")}
            </Button>
            <p className="text-muted-foreground flex-1 text-[11px]">
              {t("Rendered straight into the planner, then expires.")}
            </p>
          </div>
        </div>
        {steering.length === 0 ? (
          <Empty>{t("No steering directives")}</Empty>
        ) : (
          <ul className="flex flex-col gap-1 px-2 pb-3">
            {steering.map((s) => (
              <li key={s.id} className="rounded-md bg-muted/40 px-2 py-1.5 text-xs">
                <div className="flex items-center gap-1.5">
                  <Badge variant="outline" className="text-[10px]">
                    {s.task_id === 0 ? t("all tasks") : `#${s.task_id}`}
                  </Badge>
                  <span className="text-muted-foreground tabular-nums">
                    {t("{rounds} round(s) left", { rounds: s.remaining_rounds })}
                  </span>
                  <Button
                    size="sm"
                    variant="ghost"
                    className="ml-auto size-6 shrink-0 text-muted-foreground"
                    onClick={() => void clearSteering(s.id)}
                    disabled={guardBusy}
                    aria-label={t("Clear steering directive")}
                  >
                    <Trash2Icon className="size-3.5" />
                  </Button>
                </div>
                <p className="mt-1 line-clamp-3 break-words">{s.directive}</p>
              </li>
            ))}
          </ul>
        )}

        <div className="flex items-center justify-between border-t px-3 pt-3 pb-1">
          <h3 className="flex items-center gap-1.5 font-medium text-xs">
            <InboxIcon className="size-3.5" />
            {t("Intent queue")}
          </h3>
          <Badge variant="outline" className="text-[10px]">
            {openIntents.length}
          </Badge>
        </div>
        {loading && intents.length === 0 ? (
          <div className="flex justify-center py-6">
            <Spinner />
          </div>
        ) : intents.length === 0 ? (
          <Empty>{t("No intents yet")}</Empty>
        ) : (
          <ul className="flex flex-col gap-1 px-2 pb-2">
            {intents.slice(0, 60).map((n) => {
              const operator = n.origin === "operator";
              return (
                <li
                  key={n.id}
                  className={cn(
                    "rounded-md border px-2 py-1.5 text-xs",
                    operator ? "border-orange-500/40 bg-orange-500/5" : "border-transparent bg-muted/40",
                  )}
                >
                  <div className="flex items-center gap-1.5">
                    <StatusBadge domain="intent" value={n.state} dot />
                    <span className="text-muted-foreground">#{n.id}</span>
                    <span className="ml-auto text-muted-foreground">P{n.priority}</span>
                    {operator && (
                      <Tooltip>
                        <TooltipTrigger asChild>
                          <span className="text-orange-500">
                            <ShieldAlertIcon className="size-3.5" />
                          </span>
                        </TooltipTrigger>
                        <TooltipContent>{t("Operator injection")}</TooltipContent>
                      </Tooltip>
                    )}
                  </div>
                  <p className="mt-1 line-clamp-3 break-words text-foreground/90">{intentSummary(n)}</p>
                </li>
              );
            })}
          </ul>
        )}

        <div className="flex items-center justify-between border-t px-3 pt-3 pb-1">
          <h3 className="flex items-center gap-1.5 font-medium text-xs">
            <BrainCircuitIcon className="size-3.5" />
            {t("Falsification memory")}
          </h3>
          <Badge variant="outline" className="text-[10px] text-red-600 dark:text-red-400">
            {falsified.length}
          </Badge>
        </div>
        {hypotheses.length === 0 ? (
          <Empty>{t("No hypotheses recorded")}</Empty>
        ) : (
          <ul className="flex flex-col gap-1 px-2 pb-3">
            {hypotheses.slice(0, 30).map((h) => (
              <li key={h.id} className="rounded-md bg-muted/40 px-2 py-1.5 text-xs">
                <div className="flex items-center gap-1.5">
                  <StatusBadge domain="hypothesis" value={h.status} dot />
                  <span className="text-muted-foreground">#{h.intent_id}</span>
                </div>
                <p className="mt-1 line-clamp-3 break-words">{h.statement}</p>
                {h.status === "falsified" && h.evidence_ref && (
                  <p className="mt-0.5 truncate text-muted-foreground text-[11px]">{h.evidence_ref}</p>
                )}
              </li>
            ))}
          </ul>
        )}
      </Pane>

      {/* Pane 2 — what the workers are doing right now. */}
      <Pane
        title={t("Live activity")}
        icon={<RadarIcon className="size-4" />}
        hint={t("Polled every few seconds; the full stream lives in the Sessions tab.")}
        className="max-h-[70vh]"
      >
        {loading && activity.length === 0 ? (
          <div className="flex justify-center py-6">
            <Spinner />
          </div>
        ) : activity.length === 0 ? (
          <Empty>{t("No activity yet")}</Empty>
        ) : (
          <ul className="divide-y">
            {activity.map((a) => (
              <li key={a.seq} className="flex gap-2 px-3 py-2 text-xs">
                <span className="w-16 shrink-0 text-muted-foreground tabular-nums">{fmtTime(a.ts)}</span>
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <Badge variant="secondary" className="text-[10px]">
                      {a.worker}
                    </Badge>
                    {a.intent_id && <span className="text-muted-foreground">#{a.intent_id}</span>}
                    {a.tool && <span className="text-muted-foreground">· {a.tool}</span>}
                    {a.is_error && <span className="text-red-600 dark:text-red-400">{t("error")}</span>}
                  </div>
                  <p className={cn("mt-0.5 line-clamp-3 break-words", a.is_error && "text-red-600 dark:text-red-400")}>
                    {a.summary}
                  </p>
                </div>
              </li>
            ))}
          </ul>
        )}
      </Pane>

      {/* Pane 3 — what has been proven, and the traffic behind it. */}
      <div className="flex min-h-0 flex-col gap-4">
        <Pane
          title={t("Findings")}
          icon={<ArrowUpCircleIcon className="size-4" />}
          className="max-h-[35vh] shrink"
          bodyClassName="p-0"
        >
          {loading && findings.length === 0 ? (
            <div className="flex justify-center py-6">
              <Spinner />
            </div>
          ) : findings.length === 0 ? (
            <Empty>{t("No findings yet")}</Empty>
          ) : (
            <ul className="divide-y">
              {findings.slice(0, 50).map((f) => (
                <li key={f.id} className="flex flex-col gap-1 px-3 py-2 text-xs">
                  <div className="flex items-center gap-1.5">
                    <StatusBadge domain="severity" value={f.severity} dot />
                    <span className="min-w-0 flex-1 truncate font-medium" title={f.name || f.vulnclass}>
                      {f.name || f.vulnclass}
                    </span>
                  </div>
                  <div className="flex items-center gap-1.5 text-muted-foreground">
                    <StatusBadge domain="finding" value={f.status} />
                    <span className="ml-auto tabular-nums">{fmtTime(f.ts)}</span>
                  </div>
                </li>
              ))}
            </ul>
          )}
        </Pane>

        <Pane
          title={t("Traffic")}
          icon={<CrosshairIcon className="size-4" />}
          hint={t("Most recent exchanges captured by the recording proxy.")}
          className="min-h-[18rem] flex-1"
          bodyClassName="p-0"
        >
          {loading && traffic.length === 0 ? (
            <div className="flex justify-center py-6">
              <Spinner />
            </div>
          ) : traffic.length === 0 ? (
            <Empty>{t("No traffic captured yet")}</Empty>
          ) : (
            <ul className="divide-y">
              {traffic.map((x) => (
                <li key={x.id} className="flex items-center gap-2 px-3 py-1.5 font-mono text-[11px]">
                  <span className="w-14 shrink-0 text-muted-foreground">{x.method}</span>
                  <span
                    className={cn(
                      "w-9 shrink-0 text-right tabular-nums",
                      x.status >= 500
                        ? "text-red-600 dark:text-red-400"
                        : x.status >= 400
                          ? "text-amber-600 dark:text-amber-400"
                          : "text-emerald-600 dark:text-emerald-400",
                    )}
                  >
                    {x.status}
                  </span>
                  <span className="min-w-0 flex-1 truncate" title={x.url}>
                    {x.host}
                    {x.url.replace(/^https?:\/\/[^/]+/, "")}
                  </span>
                  <span className="shrink-0 text-muted-foreground tabular-nums">{fmtTime(x.ts)}</span>
                </li>
              ))}
            </ul>
          )}
        </Pane>
      </div>
    </div>
  );
}
