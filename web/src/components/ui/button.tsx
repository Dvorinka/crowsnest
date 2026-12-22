import { Button as BaseButton } from "@base-ui/react/button";

import { cn, cva, type VariantProps } from "@/lib/utils";

const buttonVariants = cva({
  base: "btn",
  variants: {
    variant: {
      default: "pri",
      outline: "",
      secondary: "",
      ghost: "ghost",
      destructive: "danger",
      link: "link",
    },
    size: {
      default: "",
      xs: "sm",
      sm: "sm",
      lg: "",
      icon: "icon",
      "icon-xs": "icon sm",
      "icon-sm": "icon sm",
      "icon-lg": "icon",
    },
  },
  defaultVariants: {
    variant: "default",
    size: "default",
  },
});

export function Button({
  className,
  variant = "default",
  size = "default",
  ...props
}: BaseButton.Props & VariantProps<typeof buttonVariants>) {
  return <BaseButton data-slot="button" className={cn(buttonVariants({ variant, size, className }))} {...props} />;
}

export { buttonVariants };
