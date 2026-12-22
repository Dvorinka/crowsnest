import { Checkbox as BaseCheckbox } from "@base-ui/react/checkbox";
import { IconCheck, IconMinus } from "@tabler/icons-react";

import { cn } from "@/lib/utils";

export function Checkbox({ className, ...props }: BaseCheckbox.Root.Props) {
  return (
    <BaseCheckbox.Root
      data-slot="checkbox"
      className={cn(
        "group/checkbox relative flex size-4 shrink-0 cursor-pointer items-center justify-center rounded-[4px] border border-input bg-raise-2 transition-colors outline-none",
        "focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/40",
        "data-[checked]:border-primary data-[checked]:bg-primary data-[checked]:text-primary-foreground",
        "data-[indeterminate]:border-primary data-[indeterminate]:bg-primary data-[indeterminate]:text-primary-foreground",
        "disabled:cursor-not-allowed disabled:opacity-50",
        className,
      )}
      {...props}
    >
      <BaseCheckbox.Indicator className="absolute inset-0 flex items-center justify-center">
        <IconCheck className="size-3.5 group-data-[indeterminate]/checkbox:hidden" stroke={2.4} />
        <IconMinus className="hidden size-3.5 group-data-[indeterminate]/checkbox:block" stroke={2.4} />
      </BaseCheckbox.Indicator>
    </BaseCheckbox.Root>
  );
}
