import { Input as BaseInput } from "@base-ui/react/input";
import type { ComponentPropsWithRef } from "react";

import { cn } from "@/lib/utils";

export function Input({ ref, className, ...props }: ComponentPropsWithRef<typeof BaseInput>) {
  return (
    <BaseInput
      ref={ref}
      data-slot="input"
      className={cn(
        "h-9 w-full min-w-0 rounded-[6px] border border-line-2 bg-raise-2 px-3 py-1 text-sm text-foreground transition-colors outline-none",
        "placeholder:text-text-3 focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/30",
        "disabled:cursor-not-allowed disabled:opacity-50",
        className,
      )}
      {...props}
    />
  );
}
