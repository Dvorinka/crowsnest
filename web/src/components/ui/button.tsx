// Ported from domainstack.io packages/ui/src/components/button.tsx (MIT, Jake Jarvis). See NOTICE.

import { Button as ButtonPrimitive } from "@base-ui/react/button";

import { cn, cva, type VariantProps } from "@/lib/utils";

// Renders the Pennant .btn classes (src/styles/pennant.css), so <Button> and <button className="btn">
// are the same thing. Use <Button> when Base UI needs it (render={<Link />}, dialog and menu triggers).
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

function Button({
  className,
  variant = "default",
  size = "default",
  ...props
}: ButtonPrimitive.Props & VariantProps<typeof buttonVariants>) {
  return <ButtonPrimitive data-slot="button" className={cn(buttonVariants({ variant, size, className }))} {...props} />;
}

export { Button, buttonVariants };
