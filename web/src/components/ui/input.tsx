import { Input as BaseInput } from "@base-ui/react/input";
import type { ComponentPropsWithRef } from "react";

import { cn } from "@/lib/utils";
import { DateField, DateTimeField, TimeField } from "@/components/ui/date-time-field";

type DateValueEvent = { target: { value: string } };
type DateInputProps = Omit<
  ComponentPropsWithRef<typeof BaseInput>,
  "type" | "onChange" | "value" | "defaultValue" | "min" | "max"
> & {
  value?: string;
  defaultValue?: string;
  min?: string;
  max?: string;
  onChange?: (event: DateValueEvent) => void;
};

export function Input({ ref: _ref, className, type, ...props }: ComponentPropsWithRef<typeof BaseInput>) {
  if (type === "date" || type === "datetime-local" || type === "time") {
    const fieldProps = props as DateInputProps;
    const fieldClassName = typeof className === "string" ? className : undefined;
    if (type === "datetime-local") return <DateTimeField {...fieldProps} className={fieldClassName} />;
    if (type === "time") return <TimeField {...fieldProps} className={fieldClassName} />;
    return <DateField {...fieldProps} className={fieldClassName} />;
  }
  return (
    <BaseInput
      data-slot="input"
      type={type}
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
