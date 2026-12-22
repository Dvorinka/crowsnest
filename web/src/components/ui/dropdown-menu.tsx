import { Menu } from "@base-ui/react/menu";
import { IconCheck } from "@tabler/icons-react";
import type { MouseEvent } from "react";

import { cn } from "@/lib/utils";

export const DropdownMenu = Menu.Root;
export const DropdownMenuPortal = Menu.Portal;
export const DropdownMenuTrigger = Menu.Trigger;
export const DropdownMenuGroup = Menu.Group;
export const DropdownMenuRadioGroup = Menu.RadioGroup;

export function DropdownMenuContent({
  className,
  align = "start",
  alignOffset = 0,
  side = "bottom",
  sideOffset = 6,
  ...props
}: Menu.Popup.Props & Pick<Menu.Positioner.Props, "align" | "alignOffset" | "side" | "sideOffset">) {
  return (
    <Menu.Portal>
      <Menu.Positioner align={align} alignOffset={alignOffset} side={side} sideOffset={sideOffset} className="pointer-events-auto z-50 outline-none">
        <Menu.Popup
          data-slot="dropdown-menu-content"
          className={cn(
            "max-h-[var(--available-height)] min-w-36 overflow-x-hidden overflow-y-auto rounded-[10px] border border-line-2 bg-raise p-1 text-foreground shadow-xl outline-none",
            "origin-[var(--transform-origin)] data-open:animate-in data-open:duration-100 data-open:fade-in-0 data-open:zoom-in-95",
            "data-closed:animate-out data-closed:duration-100 data-closed:fade-out-0 data-closed:zoom-out-95",
            "motion-reduce:animate-none motion-reduce:transition-none",
            className,
          )}
          {...props}
        />
      </Menu.Positioner>
    </Menu.Portal>
  );
}

export function DropdownMenuItem({
  className,
  variant = "default",
  onClick,
  onSelect,
  ...props
}: Menu.Item.Props & {
  variant?: "default" | "destructive";
  onSelect?: (event: MouseEvent<HTMLElement>) => void;
}) {
  return (
    <Menu.Item
      data-slot="dropdown-menu-item"
      data-variant={variant}
      className={cn(
        "flex cursor-pointer items-center gap-2 rounded-[6px] px-2.5 py-1.5 text-[13px] outline-none select-none",
        "focus:bg-raise-2 focus:text-foreground [&_svg]:shrink-0 [&_svg]:size-4",
        "data-disabled:pointer-events-none data-disabled:opacity-50",
        "data-[variant=destructive]:text-danger-foreground data-[variant=destructive]:focus:bg-[var(--red-wash)]",
        className,
      )}
      onClick={(event) => {
        onClick?.(event);
        onSelect?.(event);
      }}
      {...props}
    />
  );
}

export function DropdownMenuRadioItem({ className, children, ...props }: Menu.RadioItem.Props) {
  return (
    <Menu.RadioItem
      data-slot="dropdown-menu-radio-item"
      className={cn(
        "relative flex w-full cursor-pointer items-center gap-2 rounded-[6px] py-1.5 pr-8 pl-2.5 text-[13px] outline-none select-none",
        "focus:bg-raise-2 focus:text-foreground data-disabled:opacity-50 [&_svg]:shrink-0 [&_svg]:size-4",
        className,
      )}
      {...props}
    >
      <span className="pointer-events-none absolute right-2 flex size-3.5 items-center justify-center">
        <Menu.RadioItemIndicator>
          <IconCheck size={14} aria-hidden="true" />
        </Menu.RadioItemIndicator>
      </span>
      {children}
    </Menu.RadioItem>
  );
}

export function DropdownMenuLabel({ className, ...props }: Menu.GroupLabel.Props) {
  return <Menu.GroupLabel data-slot="dropdown-menu-label" className={cn("px-2.5 py-1.5 text-xs font-medium text-text-3", className)} {...props} />;
}

export function DropdownMenuSeparator({ className, ...props }: Menu.Separator.Props) {
  return <Menu.Separator data-slot="dropdown-menu-separator" className={cn("-mx-1 my-1 h-px bg-line", className)} {...props} />;
}
