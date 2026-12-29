import { Select } from "@/components/ui/select";
import { IconPlus, IconTrash } from "@tabler/icons-react";
import { useState } from "react";

import { useCreateUser, useDeleteUser, useUpdateUserRole, useUsers } from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { Section } from "@/components/status";
import { useApp } from "@/components/pennant/state";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { useTranslate } from "@/lib/i18n";
import { selectClass } from "./shared";

function AddUserDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const { t } = useTranslate();
  const create = useCreateUser();
  const [role, setRole] = useState<"viewer" | "admin">("viewer");

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("users.addUser")}</DialogTitle>
          <DialogDescription>{t("users.addUserDesc")}</DialogDescription>
        </DialogHeader>
        <form className="space-y-3" onSubmit={(event) => {
          event.preventDefault();
          const fields = new FormData(event.currentTarget);
          create.mutate({
            name: String(fields.get("name") ?? ""),
            email: String(fields.get("email") ?? ""),
            password: String(fields.get("password") ?? ""),
            role,
          }, { onSuccess: () => onOpenChange(false) });
        }}>
          <label className="grid gap-1.5 text-sm">{t("auth.name")}<Input name="name" required maxLength={120} /></label>
          <label className="grid gap-1.5 text-sm">{t("auth.email")}<Input name="email" type="email" required autoComplete="off" /></label>
          <label className="grid gap-1.5 text-sm">{t("auth.password")}<Input name="password" type="password" required minLength={12} autoComplete="new-password" /></label>
          <label className="grid gap-1.5 text-sm">{t("users.role")}
            <Select className={selectClass} value={role} onChange={(event) => setRole(event.target.value === "admin" ? "admin" : "viewer")}>
              <option value="viewer">{t("users.viewer")}</option>
              <option value="admin">{t("users.admin")}</option>
            </Select>
          </label>
          {create.error && <p role="alert" className="text-sm text-danger-foreground">{create.error.message}</p>}
          <DialogFooter>
            <Button type="submit" disabled={create.isPending}>{t("auth.createAccount")}</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

export function UserSettings() {
  const { t } = useTranslate();
  const app = useApp();
  const list = useUsers();
  const update = useUpdateUserRole();
  const remove = useDeleteUser();
  const [open, setOpen] = useState(false);
  const pending = update.isPending || remove.isPending;
  const error = update.error ?? remove.error;

  return (
    <Section title={t("users.title")} actions={<Button variant="outline" size="sm" onClick={() => setOpen(true)}><IconPlus /> {t("users.addUser")}</Button>}>
      {open && <AddUserDialog open={open} onOpenChange={setOpen} />}
      {error && <p role="alert" className="mb-3 text-sm text-danger-foreground">{error.message}</p>}
      <QueryState loading={list.isPending} error={list.error}>
        <ul className="divide-y">
          {list.data?.map((person) => (
            <li key={person.id} className="flex flex-wrap items-center justify-between gap-3 py-3 first:pt-0 last:pb-0">
              <div className="min-w-0">
                <div className="break-words text-sm font-medium">{person.name}</div>
                <div className="break-all text-xs text-muted-foreground">{person.email}</div>
              </div>
              {person.role === "owner" ? <span className="tag">{t("users.owner")}</span> : (
                <div className="flex items-center gap-2">
                  <Select className={selectClass} aria-label={`Role for ${person.email}`} value={person.role} disabled={pending} onChange={async (event) => {
                    const role = event.target.value === "admin" ? "admin" : "viewer";
                    if (await app.confirm({
                      title: t("settings.changeRole", { email: person.email, role: t(`users.${role}`) }),
                      action: t("common.save"),
                      danger: true,
                    })) {
                      remove.reset();
                      update.mutate({ id: person.id, role });
                    }
                  }}>
                    <option value="admin">{t("users.admin")}</option>
                    <option value="viewer">{t("users.viewer")}</option>
                  </Select>
                  <Button size="icon-sm" variant="ghost" aria-label={`Remove ${person.email}`} disabled={pending} onClick={async () => {
                    if (await app.confirm({
                      title: t("settings.removeUser", { email: person.email }),
                      body: t("settings.removeConfirm"),
                      action: t("common.delete"),
                      danger: true,
                    })) {
                      update.reset();
                      remove.mutate(person.id);
                    }
                  }}><IconTrash /></Button>
                </div>
              )}
            </li>
          ))}
        </ul>
      </QueryState>
    </Section>
  );
}
