"use client";

import * as React from "react";

import { OctagonXIcon } from "lucide-react";
import { toast } from "sonner";

import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { Textarea } from "@/components/ui/textarea";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { cn } from "@/lib/utils";

// KillSwitch is the global halt control (3D.3). One confirmed click pauses every
// non-terminal task, stops the workers and — unless the operator opts out —
// revokes every live session by bumping the server's session version. The
// server writes logs/teardown-<timestamp>.log either way, so the halt leaves an
// on-disk record even after the session that ordered it is gone.
export function KillSwitch({
  className,
  size = "sm",
  onDone,
}: {
  className?: string;
  size?: "xs" | "sm" | "default";
  onDone?: () => void;
}) {
  const [open, setOpen] = React.useState(false);
  const [busy, setBusy] = React.useState(false);
  const [reason, setReason] = React.useState("");

  async function engage() {
    if (busy) return;
    setBusy(true);
    try {
      const r = await api.operatorHalt({ reason: reason.trim() || undefined });
      const count = r.tasks_halted.length;
      if (r.failures.length > 0) {
        toast.warning(t("Kill switch engaged with {count} failure(s)", { count: r.failures.length }), {
          description: r.failures.join("; "),
        });
      } else {
        toast.success(t("Kill switch engaged — {count} task(s) halted", { count }));
      }
      setOpen(false);
      setReason("");
      onDone?.();
      if (r.sessions_revoked) {
        // Every session is dead, including this one: send the operator back to
        // login instead of letting the next request 401 mid-click.
        window.setTimeout(() => {
          window.location.href = "/login";
        }, 1200);
      }
    } catch (e) {
      toast.error(t("Kill switch failed: {error}", { error: (e as Error).message }));
    } finally {
      setBusy(false);
    }
  }

  return (
    <AlertDialog open={open} onOpenChange={setOpen}>
      <AlertDialogTrigger asChild>
        <Button variant="destructive" size={size} className={cn("font-semibold", className)}>
          <OctagonXIcon data-icon="inline-start" />
          {t("Halt")}
        </Button>
      </AlertDialogTrigger>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{t("Engage the kill switch?")}</AlertDialogTitle>
          <AlertDialogDescription>
            {t(
              "Every running task is paused and every worker stops. Sessions are revoked too, so you will be returned to the login screen. A teardown record is written to the logs directory.",
            )}
          </AlertDialogDescription>
        </AlertDialogHeader>
        <div className="flex flex-col gap-2">
          <label className="text-muted-foreground text-xs" htmlFor="kill-switch-reason">
            {t("Reason (recorded in the teardown log)")}
          </label>
          <Textarea
            id="kill-switch-reason"
            value={reason}
            onChange={(e) => setReason(e.target.value)}
            placeholder={t("e.g. runaway scope, unexpected outbound traffic")}
            rows={2}
            maxLength={500}
          />
        </div>
        <AlertDialogFooter>
          <AlertDialogCancel disabled={busy}>{t("Cancel")}</AlertDialogCancel>
          <AlertDialogAction
            disabled={busy}
            onClick={(e) => {
              e.preventDefault();
              void engage();
            }}
            className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
          >
            {busy ? <Spinner /> : <OctagonXIcon data-icon="inline-start" />}
            {t("Engage kill switch")}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
