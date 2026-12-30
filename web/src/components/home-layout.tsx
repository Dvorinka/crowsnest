import { IconArrowDown, IconArrowUp, IconLayoutGrid, IconTrash } from "@tabler/icons-react";
import { useState } from "react";

import { usePrefs } from "@/components/prefs";
import { Seg } from "@/components/pennant/kit";
import { Modal } from "@/components/pennant/overlay";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { useTranslate } from "@/lib/i18n";
import { navItems, visible, useModules } from "@/lib/modules";
import { HOME_SECTIONS, type HomeSectionId, type PreferenceThreshold, type Spacing } from "@/lib/prefs";

/** Customise the Home layout, spacing and pinned menu entries. Everything is
 *  saved per person; Reset puts the defaults back in one press. */
export function HomeLayoutButton() {
  const [open, setOpen] = useState(false);
  const { t } = useTranslate();
  return (
    <>
      <button type="button" className="btn" onClick={() => setOpen(true)}>
        <IconLayoutGrid size={15} />{label(t, "daily.customise", "Customise")}
      </button>
      <HomeLayoutDialog open={open} onClose={() => setOpen(false)} />
    </>
  );
}

function label(t: (key: string, vars?: Record<string, string | number>) => string, key: string, fallback: string, vars?: Record<string, string | number>) {
  const v = t(key, vars);
  return v === key ? fallback.replace(/\{\{(\w+)\}\}/g, (_m, k: string) => String(vars?.[k] ?? "")) : v;
}

export function HomeLayoutDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { t } = useTranslate();
  const { prefs, update, reset } = usePrefs();
  const on = useModules();
  const [tagName, setTagName] = useState("");

  const sectionLabel = (id: HomeSectionId) => {
    const key = `daily.section_${id}`;
    return label(t, key, HOME_SECTIONS.find((s) => s.id === id)?.label ?? id);
  };
  const toggle = (id: HomeSectionId, show: boolean) => {
    update({ homeHidden: show ? prefs.homeHidden.filter((x) => x !== id) : [...prefs.homeHidden, id] });
  };
  const move = (index: number, delta: number) => {
    const next = [...prefs.homeOrder];
    const goal = index + delta;
    if (goal < 0 || goal >= next.length) return;
    [next[index], next[goal]] = [next[goal]!, next[index]!];
    update({ homeOrder: next });
  };
  const togglePin = (id: string, pinned: boolean) => {
    update({ pinnedNav: pinned ? [...prefs.pinnedNav, id] : prefs.pinnedNav.filter((x) => x !== id) });
  };
  const navLabel = (id: string, fallback: string) => {
    const v = t(`nav.${id}`);
    return v === `nav.${id}` ? fallback : v;
  };

  return (
    <Modal open={open} onClose={onClose} label={label(t, "daily.customiseTitle", "Customise layout")} className="home-layout">
      <div className="hl">
        <header>
          <h2>{label(t, "daily.customiseTitle", "Customise layout")}</h2>
          <p className="sub">{label(t, "daily.customiseHint", "Saved to your account. A new person starts from the defaults.")}</p>
        </header>

        <section>
          <h3>{label(t, "daily.homeSections", "Home sections")}</h3>
          {prefs.homeOrder.map((id, i) => {
            const name = sectionLabel(id);
            const shown = !prefs.homeHidden.includes(id);
            return (
              <div className="hl-row" key={id}>
                <label className="hl-check">
                  <Checkbox checked={shown} onCheckedChange={(c) => toggle(id, Boolean(c))} aria-label={label(t, "daily.showSection", "Show {{name}}", { name })} />
                  <span>{name}</span>
                </label>
                <span className="hl-move">
                  <button type="button" className="icon-btn" disabled={i === 0} onClick={() => move(i, -1)} aria-label={label(t, "daily.moveUp", "Move {{name}} up", { name })}>
                    <IconArrowUp size={15} />
                  </button>
                  <button type="button" className="icon-btn" disabled={i === prefs.homeOrder.length - 1} onClick={() => move(i, 1)} aria-label={label(t, "daily.moveDown", "Move {{name}} down", { name })}>
                    <IconArrowDown size={15} />
                  </button>
                </span>
              </div>
            );
          })}
        </section>

        <section>
          <h3>{label(t, "daily.spacing", "Spacing")}</h3>
          <Seg
            size="sm"
            label={label(t, "daily.spacing", "Spacing")}
            value={prefs.spacing}
            onChange={(v) => update({ spacing: v as Spacing })}
            items={[{ value: "comfortable", label: label(t, "daily.comfortable", "Comfortable") }, { value: "compact", label: label(t, "daily.compact", "Compact") }]}
          />
        </section>

        <section>
          <h3>{label(t, "daily.pinnedNav", "Pinned menu entries")}</h3>
          <p className="sub">{label(t, "daily.pinnedNavHint", "Pinned entries stay at the top of the sidebar.")}</p>
          <div className="hl-pins">
            {navItems.filter((item) => !item.parent && visible(item, on)).map((item) => (
              <label className="hl-pin" key={item.id}>
                <Checkbox
                  checked={prefs.pinnedNav.includes(item.id)}
                  onCheckedChange={(c) => togglePin(item.id, Boolean(c))}
                />
                <item.icon size={15} />
                <span>{navLabel(item.id, item.label)}</span>
              </label>
            ))}
          </div>
        </section>

        <section>
          <h3>{label(t, "daily.thresholds", "Host alert thresholds (%)")}</h3>
          <p className="sub">{label(t, "daily.thresholdsHint", "Warn when a host passes these levels. A tag value overrides the default.")}</p>
          <div className="hl-thresholds">
            <ThresholdRow
              name={label(t, "daily.thresholdDefault", "Default")}
              value={prefs.thresholds.default ?? {}}
              onChange={(next) => update({ thresholds: { ...prefs.thresholds, default: next } })}
              cpuLabel={label(t, "daily.cpu", "CPU")}
              memLabel={label(t, "daily.memory", "Memory")}
              diskLabel={label(t, "daily.disk", "Disk")}
            />
            {Object.entries(prefs.thresholds.tags ?? {}).map(([tag, value]) => (
              <ThresholdRow
                key={tag}
                name={tag}
                value={value}
                onChange={(next) => {
                  const tags = { ...(prefs.thresholds.tags ?? {}) };
                  if (next) tags[tag] = next; else delete tags[tag];
                  update({ thresholds: { ...prefs.thresholds, tags } });
                }}
                onRemove={() => {
                  const tags = { ...(prefs.thresholds.tags ?? {}) };
                  delete tags[tag];
                  update({ thresholds: { ...prefs.thresholds, tags } });
                }}
                removeLabel={label(t, "daily.removeTag", "Remove {{name}}", { name: tag })}
                cpuLabel={label(t, "daily.cpu", "CPU")}
                memLabel={label(t, "daily.memory", "Memory")}
                diskLabel={label(t, "daily.disk", "Disk")}
              />
            ))}
          </div>
          <form
            className="hl-add-tag"
            onSubmit={(e) => {
              e.preventDefault();
              const name = tagName.trim();
              if (!name) return;
              const tags = { ...(prefs.thresholds.tags ?? {}), [name]: prefs.thresholds.tags?.[name] ?? { cpuPercent: prefs.thresholds.default?.cpuPercent ?? 90 } };
              update({ thresholds: { ...prefs.thresholds, tags } });
              setTagName("");
            }}
          >
            <Input value={tagName} onChange={(e) => setTagName(e.target.value)} placeholder="prod" maxLength={64} aria-label={label(t, "daily.tagName", "Tag name")} />
            <button type="submit" className="btn sm" disabled={!tagName.trim()}>{label(t, "daily.addTag", "Add tag")}</button>
          </form>
        </section>

        <footer>
          <button type="button" className="btn ghost" onClick={reset}>{label(t, "daily.resetLayout", "Reset to defaults")}</button>
          <button type="button" className="btn pri" onClick={onClose}>{t("common.close")}</button>
        </footer>
      </div>
    </Modal>
  );
}

const cleanThreshold = (value: PreferenceThreshold): PreferenceThreshold | undefined => {
  const out: PreferenceThreshold = {};
  if (typeof value.cpuPercent === "number" && Number.isFinite(value.cpuPercent)) out.cpuPercent = value.cpuPercent;
  if (typeof value.memoryPercent === "number" && Number.isFinite(value.memoryPercent)) out.memoryPercent = value.memoryPercent;
  if (typeof value.diskPercent === "number" && Number.isFinite(value.diskPercent)) out.diskPercent = value.diskPercent;
  return Object.keys(out).length ? out : undefined;
};

const parsePercent = (text: string): number | undefined => {
  const n = Number(text);
  return text.trim() !== "" && Number.isFinite(n) ? n : undefined;
};

function ThresholdRow({ name, value, onChange, onRemove, removeLabel, cpuLabel, memLabel, diskLabel }: {
  name: string;
  value: PreferenceThreshold;
  onChange: (next: PreferenceThreshold | undefined) => void;
  onRemove?: () => void;
  removeLabel?: string;
  cpuLabel: string;
  memLabel: string;
  diskLabel: string;
}) {
  const set = (key: keyof PreferenceThreshold, text: string) => {
    const next = cleanThreshold({ ...value, [key]: parsePercent(text) });
    onChange(next);
  };
  const input = (key: keyof PreferenceThreshold, label: string, max: number) => (
    <label className="hl-thr">
      <span>{label}</span>
      <Input
        type="number"
        min={1}
        max={max}
        value={value[key] ?? ""}
        onChange={(e) => set(key, e.target.value)}
        placeholder="90"
        aria-label={`${name} ${label}`}
      />
    </label>
  );
  return (
    <div className="hl-threshold-row">
      <span className="hl-threshold-name">{name}</span>
      {input("cpuPercent", cpuLabel, 100)}
      {input("memoryPercent", memLabel, 100)}
      {input("diskPercent", diskLabel, 100)}
      {onRemove && (
        <button type="button" className="icon-btn" aria-label={removeLabel} onClick={onRemove}>
          <IconTrash size={14} />
        </button>
      )}
    </div>
  );
}
