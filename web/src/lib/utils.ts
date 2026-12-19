// Ported from domainstack.io packages/ui/src/utils.ts (MIT, Jake Jarvis). See NOTICE.
import { cn as mergeClasses } from "cn";
import { defineConfig } from "cva/config";

export const { cva, cx: cn } = defineConfig({ cx: mergeClasses });

export type { VariantProps } from "cva";
