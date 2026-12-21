import { Link } from "react-router";

import { Mark } from "@/components/status";
import { Button } from "@/components/ui/button";
import { useTranslate } from "@/lib/i18n";

export function NotFound() {
  const { t } = useTranslate();
  return (
    <div className="flex flex-col items-center py-24 text-center">
      <Mark className="size-12 text-muted-foreground/40" />
      <h1 className="mt-6 text-xl font-semibold">{t("notFound.title")}</h1>
      <p className="mt-2 text-muted-foreground">{t("notFound.description")}</p>
      <Button className="mt-6" render={<Link to="/" />} nativeButton={false}>
        {t("notFound.backToOverview")}
      </Button>
    </div>
  );
}
