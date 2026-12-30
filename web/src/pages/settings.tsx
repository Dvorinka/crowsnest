import { Tabs } from "@base-ui/react/tabs";
import { useSearchParams } from "react-router";

import { useMe } from "@/api/hooks";
import { PageHeader } from "@/components/status";
import { SQLConsoleSection } from "@/components/pennant/SQLConsoleSection";
import { useTranslate } from "@/lib/i18n";
import { APISettings } from "@/modules/settings/APISettings";
import { AuditSettings } from "@/modules/settings/AuditSettings";
import { ConnectSettings } from "@/modules/settings/ConnectSettings";
import { GeneralSettings } from "@/modules/settings/GeneralSettings";
import { ImportSettings } from "@/modules/settings/ImportSettings";
import { ModulesSettings } from "@/modules/settings/ModulesSettings";
import { PrivacySettings } from "@/modules/settings/PrivacySettings";
import { ProbeSettings } from "@/modules/settings/ProbeSettings";
import { ProjectsSettings } from "@/modules/settings/ProjectSettings";
import { RuntimeSettings } from "@/modules/settings/RuntimeSettings";
import { UserSettings } from "@/modules/settings/UserSettings";

export { ChannelsSettings } from "@/modules/settings/NotificationsSettings";
export { RoutingRulesSettings } from "@/modules/settings/NotificationRulesSettings";

export function SettingsPage() {
  const { t } = useTranslate();
  const me = useMe();
  const isOwner = me.data?.user.role === "owner";
  const isAdmin = isOwner || me.data?.user.role === "admin";
  const [params, setParams] = useSearchParams();
  const requestedTab = params.get("tab");
  const tabs = ["projects", "modules", "runtime", "connect", "api", "import", "probes", ...(isAdmin ? ["sql", "privacy", "audit"] : []), ...(isOwner ? ["users"] : [])];
  const tab = requestedTab && tabs.includes(requestedTab) ? requestedTab : "general";
  return (
    <div className="page">
      <PageHeader title={t("settings.title")} description={me.data ? t("settings.signedInAs", { email: me.data.user.email, role: me.data.user.role }) : t("settings.instanceSettings")} />
      <Tabs.Root className="grid gap-4" value={tab} onValueChange={(v) => setParams(v === "general" ? {} : { tab: String(v) }, { replace: true })}>
        <Tabs.List className="tabs settings-tabs" aria-label={t("settings.title")}>
          <Tabs.Tab value="general">{t("settings.general")}</Tabs.Tab>
          <Tabs.Tab value="projects">{t("settings.projects")}</Tabs.Tab>
          <Tabs.Tab value="modules">{t("settings.modules")}</Tabs.Tab>
          <Tabs.Tab value="runtime">{t("settings.runtime")}</Tabs.Tab>
          <Tabs.Tab value="connect">{t("settings.connect")}</Tabs.Tab>
          <Tabs.Tab value="api">{t("settings.api")}</Tabs.Tab>
          <Tabs.Tab value="import">{t("settings.import")}</Tabs.Tab>
          <Tabs.Tab value="probes">{t("settings.probes")}</Tabs.Tab>
          {isAdmin && <Tabs.Tab value="sql">{t("settings.sqlConsole")}</Tabs.Tab>}
          {isAdmin && <Tabs.Tab value="privacy">{t("settings.privacy")}</Tabs.Tab>}
          {isAdmin && <Tabs.Tab value="audit">{t("settings.audit")}</Tabs.Tab>}
          {isOwner && <Tabs.Tab value="users">{t("settings.users")}</Tabs.Tab>}
        </Tabs.List>
        <Tabs.Panel value="general"><GeneralSettings /></Tabs.Panel>
        <Tabs.Panel value="projects"><ProjectsSettings /></Tabs.Panel>
        <Tabs.Panel value="modules"><ModulesSettings /></Tabs.Panel>
        <Tabs.Panel value="runtime"><RuntimeSettings editable={isAdmin} /></Tabs.Panel>
        <Tabs.Panel value="connect"><ConnectSettings /></Tabs.Panel>
        <Tabs.Panel value="api"><APISettings /></Tabs.Panel>
        <Tabs.Panel value="import"><ImportSettings /></Tabs.Panel>
        <Tabs.Panel value="probes"><ProbeSettings editable={isOwner || me.data?.user.role === "admin"} /></Tabs.Panel>
        {isAdmin && <Tabs.Panel value="sql"><SQLConsoleSection /></Tabs.Panel>}
        {isAdmin && <Tabs.Panel value="privacy"><PrivacySettings /></Tabs.Panel>}
        {isAdmin && <Tabs.Panel value="audit"><AuditSettings /></Tabs.Panel>}
        {isOwner && <Tabs.Panel value="users"><UserSettings /></Tabs.Panel>}
      </Tabs.Root>
    </div>
  );
}
