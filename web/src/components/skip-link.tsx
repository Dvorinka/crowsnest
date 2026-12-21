import { useTranslate } from "@/lib/i18n";

export function SkipLink() {
  const { t } = useTranslate();
  return (
    <a
      href="#main"
      className="sr-only focus:not-sr-only focus:absolute focus:top-4 focus:left-4 focus:z-50 focus:rounded-md focus:border focus:border-ring focus:bg-background focus:px-4 focus:py-2 focus:text-sm focus:font-medium"
    >
      {t("common.skipToMain")}
    </a>
  );
}
