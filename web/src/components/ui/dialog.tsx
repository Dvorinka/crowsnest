import { Dialog as BaseDialog } from "@base-ui/react/dialog";
import { IconX } from "@tabler/icons-react";
import type { ComponentPropsWithoutRef } from "react";

import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

export const Dialog = BaseDialog.Root;
export const DialogTrigger = BaseDialog.Trigger;
export const DialogPortal = BaseDialog.Portal;

export function DialogClose({ className, ...props }: BaseDialog.Close.Props) {
  return (
    <BaseDialog.Close
      data-slot="dialog-close"
      render={
        <Button variant="ghost" size="icon-xs" className={className}>
          <IconX size={15} />
          <span className="sr-only">Close</span>
        </Button>
      }
      {...props}
    />
  );
}

export function DialogOverlay({ className, ...props }: BaseDialog.Backdrop.Props) {
  return (
    <BaseDialog.Backdrop
      data-slot="dialog-overlay"
      className={cn(
        "fixed inset-0 z-50 bg-[color-mix(in_oklab,var(--void)_72%,transparent)] backdrop-blur-xs",
        "data-open:animate-in data-open:duration-150 data-open:fade-in-0",
        "data-closed:animate-out data-closed:duration-150 data-closed:fade-out-0",
        "motion-reduce:animate-none motion-reduce:transition-none",
        className,
      )}
      {...props}
    />
  );
}

export function DialogContent({
  className,
  children,
  showCloseButton = true,
  ...props
}: BaseDialog.Popup.Props & { showCloseButton?: boolean }) {
  return (
    <BaseDialog.Portal>
      <DialogOverlay forceRender />
      <BaseDialog.Viewport className="fixed inset-0 z-50 flex items-center justify-center overflow-hidden p-4 sm:py-12">
        <BaseDialog.Popup
          data-slot="dialog-content"
          className={cn(
            "relative flex max-h-full min-h-0 w-[min(36rem,calc(100vw-2rem))] max-w-full flex-col overflow-hidden",
            "gap-4 rounded-[12px] border border-line-2 bg-raise p-5 text-foreground shadow-xl outline-none",
            "data-open:animate-in data-open:duration-150 data-open:fade-in-0 data-open:zoom-in-95",
            "data-closed:animate-out data-closed:duration-150 data-closed:fade-out-0 data-closed:zoom-out-95",
            "motion-reduce:animate-none motion-reduce:transition-none",
            className,
          )}
          {...props}
        >
          {children}
          {showCloseButton && <DialogClose className="absolute top-3 right-3" />}
        </BaseDialog.Popup>
      </BaseDialog.Viewport>
    </BaseDialog.Portal>
  );
}

export function DialogHeader({ className, ...props }: ComponentPropsWithoutRef<"div">) {
  return <div data-slot="dialog-header" className={cn("grid gap-1 pr-8 text-left", className)} {...props} />;
}

export function DialogFooter({ className, ...props }: ComponentPropsWithoutRef<"div">) {
  return (
    <div
      data-slot="dialog-footer"
      className={cn(
        "-mx-5 -mb-5 flex flex-col-reverse gap-2 rounded-b-[12px] border-t border-line bg-raise-2 px-5 py-3 sm:flex-row sm:justify-end",
        className,
      )}
      {...props}
    />
  );
}

export function DialogTitle({ className, ...props }: BaseDialog.Title.Props) {
  return <BaseDialog.Title data-slot="dialog-title" className={cn("text-base font-semibold tracking-[-0.02em]", className)} {...props} />;
}

export function DialogDescription({ className, ...props }: BaseDialog.Description.Props) {
  return <BaseDialog.Description data-slot="dialog-description" className={cn("text-[13px] text-text-3", className)} {...props} />;
}
