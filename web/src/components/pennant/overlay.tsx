import { IconX } from "@tabler/icons-react";
import { useEffect, useRef, type ReactNode } from "react";
import { useApp } from "@/components/pennant/state";
import { useTranslate } from "@/lib/i18n";
import { Pennant } from "@/components/pennant/kit";

/** Side panel over the right edge (a bottom sheet on phones). Esc or the scrim closes it. */
export function Drawer({ open, onClose, label, children }: { open: boolean; onClose: () => void; label: string; children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null);
  const close = useRef(onClose);
  close.current = onClose;
  useEffect(() => {
    if (!open) return;
    const back = document.activeElement as HTMLElement | null;
    const drawer = ref.current;
    drawer?.focus();
    const k = (e: KeyboardEvent) => {
      if (document.querySelector("dialog[open]")) return;
      if (e.key === "Escape") {
        e.preventDefault();
        close.current();
        return;
      }
      if (e.key !== "Tab" || !drawer) return;
      const focusable = Array.from(
        drawer.querySelectorAll<HTMLElement>('a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'),
      ).filter((element) => element.getClientRects().length > 0 && getComputedStyle(element).visibility !== "hidden");
      if (focusable.length === 0) {
        e.preventDefault();
        drawer.focus();
        return;
      }
      const first = focusable[0]!;
      const last = focusable[focusable.length - 1]!;
      if (!drawer.contains(document.activeElement)) {
        e.preventDefault();
        (e.shiftKey ? last : first).focus();
      } else if (e.shiftKey && (document.activeElement === first || document.activeElement === drawer)) {
        e.preventDefault();
        last.focus();
      } else if (!e.shiftKey && document.activeElement === last) {
        e.preventDefault();
        first.focus();
      }
    };
    addEventListener("keydown", k);
    return () => {
      removeEventListener("keydown", k);
      const restore = back?.isConnected && back.getClientRects().length > 0 && getComputedStyle(back).visibility !== "hidden"
        ? back
        : document.querySelector<HTMLElement>("main#main");
      restore?.focus?.();
    };
  }, [open]);
  if (!open) return null;
  return (
    <>
      <div className="scrim" onClick={onClose} aria-hidden="true" />
      <aside ref={ref} tabIndex={-1} className="drawer" role="dialog" aria-modal="true" aria-label={label}>
        {children}
      </aside>
    </>
  );
}

/** Centred dialog on the native <dialog>, so focus and Esc come for free. */
export function Modal({ open, onClose, label, children, className }: { open: boolean; onClose: () => void; label: string; children: ReactNode; className?: string }) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const d = ref.current;
    if (!d) return;
    if (open && !d.open) d.showModal();
    if (!open && d.open) d.close();
  }, [open]);
  return (
    <dialog
      ref={ref}
      className={className ? `modal ${className}` : "modal"}
      aria-label={label}
      onClose={onClose}
      onClick={(e) => {
        if (e.target === ref.current) onClose();
      }}
    >
      {open && children}
    </dialog>
  );
}

/** The one confirmation dialog, driven by `useApp().confirm`. Rendered once in the shell. */
export function ConfirmDialog() {
  const { confirming: q } = useApp();
  const { t } = useTranslate();
  const answer = (ok: boolean) => q?.resolve(ok);
  return (
    <Modal open={!!q} onClose={() => answer(false)} label={q?.title ?? "Confirm"} className="confirm">
      {q && (
        <div className="confirm-b">
          <h2>{q.title}</h2>
          {q.body && <p>{q.body}</p>}
          <div className="confirm-a">
            <button type="button" className="btn" autoFocus onClick={() => answer(false)}>
              {t("common.cancel")}
            </button>
            <button type="button" className={q.danger ? "btn danger" : "btn pri"} onClick={() => answer(true)}>
              {q.action}
            </button>
          </div>
        </div>
      )}
    </Modal>
  );
}

export function Toasts() {
  const { toasts, dismiss } = useApp();
  return (
    <div className="toasts" role="status" aria-live="polite">
      {toasts.map((t) => (
        <div className="toast" key={t.id}>
          <Pennant status={t.tone ?? "up"} size={14} />
          <span style={{ flex: 1 }}>{t.text}</span>
          {t.action && (
            <button
              type="button"
              className="btn sm ghost"
              onClick={() => {
                t.action!.run();
                dismiss(t.id);
              }}
            >
              {t.action.label}
            </button>
          )}
          <button type="button" className="icon-btn" aria-label="Dismiss" onClick={() => dismiss(t.id)}>
            <IconX size={13} />
          </button>
        </div>
      ))}
    </div>
  );
}
