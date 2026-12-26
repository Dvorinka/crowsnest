import { IconPlus, IconTrash } from "@tabler/icons-react";
import { useEffect, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { api } from "@/api/client";
import { keys, useCreateProject, useDeleteProject, useMe, useProjects, useUpdateProject, useWorkspaces, type Project } from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { Section } from "@/components/status";
import { useApp } from "@/components/pennant/state";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { useTranslate } from "@/lib/i18n";

function ProjectDialog({ open, onOpenChange, workspaceId, project }: { open: boolean; onOpenChange: (o: boolean) => void; workspaceId: string; project?: Project }) {
  const { t } = useTranslate();
  const { toast } = useApp();
  const create = useCreateProject();
  const update = useUpdateProject();
  const [name, setName] = useState("");
  const [slug, setSlug] = useState("");
  useEffect(() => {
    if (!open) return;
    setName(project?.name ?? "");
    setSlug(project?.slug ?? "");
  }, [open, project]);
  const pending = create.isPending || update.isPending;
  const error = create.error ?? update.error;
  const submit = async () => {
    const cleanName = name.trim();
    const cleanSlug = slug.trim();
    if (!cleanName) return;
    if (project) {
      await update.mutateAsync({ id: project.id, body: { name: cleanName, ...(cleanSlug ? { slug: cleanSlug } : {}) } });
      toast("Project updated", { tone: "up" });
    } else {
      await create.mutateAsync({ workspaceId, body: { name: cleanName, ...(cleanSlug ? { slug: cleanSlug } : {}) } });
      toast("Project created", { tone: "up" });
    }
    onOpenChange(false);
  };
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{project ? t("settings.renameProject") : t("settings.newProject")}</DialogTitle>
          <DialogDescription>{t("settings.projectsDesc")}</DialogDescription>
        </DialogHeader>
        <div className="space-y-3">
          <label className="grid gap-1.5 text-[13px] font-medium">{t("settings.projectName")}
            <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="Customer portal" maxLength={120} />
          </label>
          <label className="grid gap-1.5 text-[13px] font-medium">{t("settings.projectSlug")}
            <Input value={slug} onChange={(e) => setSlug(e.target.value.toLowerCase())} placeholder="customer-portal" className="font-mono" maxLength={63} />
          </label>
          {error && <p role="alert" className="text-[13px] text-danger-foreground">{error.message}</p>}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>{t("common.cancel")}</Button>
          <Button disabled={!name.trim() || pending} onClick={() => void submit()}>{project ? t("common.save") : t("settings.createProject")}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function ProjectsSettings() {
  const { t } = useTranslate();
  const app = useApp();
  const qc = useQueryClient();
  const me = useMe();
  const workspacesQ = useWorkspaces();
  const workspaceId = me.data?.workspaceId || workspacesQ.data?.[0]?.id || "";
  const projectsQ = useProjects(workspaceId || undefined);
  const del = useDeleteProject();
  const [addOpen, setAddOpen] = useState(false);
  const [editing, setEditing] = useState<Project | undefined>();

  const switchTo = async (project: Project) => {
    try {
      const { error } = await api.GET("/workspaces", { params: { header: { "X-Crowsnest-Project": project.id } } });
      if (error) throw new Error("switch failed");
      await qc.refetchQueries({ queryKey: keys.me });
      await Promise.all([
        qc.invalidateQueries({ queryKey: keys.projectModules(project.id) }),
        qc.invalidateQueries({ queryKey: ["all-project-vitals"] }),
        qc.invalidateQueries({ queryKey: keys.workspaces }),
      ]);
      app.toast(`Switched to ${project.name}`, { tone: "up" });
    } catch {
      app.toast("Could not switch project.", { tone: "down" });
    }
  };

  if (workspacesQ.isPending || projectsQ.isPending) return <QueryState loading error={null}>{null}</QueryState>;
  if (workspacesQ.error || projectsQ.error) return <QueryState loading={false} error={workspacesQ.error ?? projectsQ.error}>{null}</QueryState>;
  const projects = projectsQ.data ?? [];
  const canWrite = ["owner", "admin", "member"].includes(me.data?.workspaceRole ?? me.data?.user.role ?? "");

  return (
    <Section
      title={t("settings.projectsTitle")}
      description={t("settings.projectsDesc")}
      actions={canWrite && workspaceId && <Button size="sm" variant="outline" onClick={() => setAddOpen(true)}><IconPlus /> {t("settings.newProject")}</Button>}
    >
      <div className="divide-y rounded-lg border border-line bg-raise-2">
        {projects.map((p) => {
          const isCurrent = p.id === me.data?.projectId;
          const isDefault = p.id === "proj_default";
          return (
            <div key={p.id} className="flex flex-wrap items-center gap-3 px-4 py-3 text-[13px]">
              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-2 font-medium">
                  <span className="truncate">{p.name}</span>
                  {isCurrent && <span className="pill up">{t("settings.currentProject")}</span>}
                </div>
                <div className="font-mono text-xs text-text-3">{p.slug}</div>
              </div>
              {!isCurrent && <Button size="sm" variant="ghost" onClick={() => void switchTo(p)}>{t("settings.switchProject")}</Button>}
              {canWrite && <Button size="sm" variant="ghost" onClick={() => setEditing(p)}>{t("common.edit")}</Button>}
              {canWrite && !isDefault && projects.length > 1 && (
                <Button
                  size="icon-sm"
                  variant="ghost"
                  aria-label={`Delete ${p.name}`}
                  className="text-danger-foreground"
                  disabled={del.isPending}
                  onClick={async () => {
                    if (await app.confirm({ title: t("settings.deleteProject", { name: p.name }), body: t("settings.deleteProjectBody"), action: t("common.delete"), danger: true })) {
                      del.mutate(p.id, {
                        onSuccess: () => {
                          void qc.invalidateQueries({ queryKey: keys.projects(workspaceId) });
                          app.toast("Project deleted", { tone: "up" });
                        },
                        onError: (err) => app.toast(err.message, { tone: "down" }),
                      });
                    }
                  }}
                >
                  <IconTrash />
                </Button>
              )}
            </div>
          );
        })}
      </div>
      {workspaceId && <ProjectDialog open={addOpen} onOpenChange={setAddOpen} workspaceId={workspaceId} />}
      {workspaceId && <ProjectDialog open={!!editing} project={editing} onOpenChange={(o) => !o && setEditing(undefined)} workspaceId={workspaceId} />}
    </Section>
  );
}
