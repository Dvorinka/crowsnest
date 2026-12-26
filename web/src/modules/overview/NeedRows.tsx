import { Link } from "react-router";

import { Pennant, type Status } from "@/components/pennant/kit";
import type { Need } from "./helpers";

export function EdgeLaneRow({ href, label, status, figure, signal }: { href: string; label: string; status: Status; figure: string; signal?: string }) {
  return (
    <Link className="edge-lane" to={href}>
      <Pennant status={status} size={14} />
      <span className="edge-name">{label}</span>
      <span className="edge-fig tabular-nums">{figure}</span>
      {signal && <span className="edge-signal">{signal}</span>}
    </Link>
  );
}

export function NeedRow({
  need,
  activeProjectId,
  onInspect,
  onOpenProject,
}: {
  need: Need;
  activeProjectId: string;
  onInspect: (id: string) => Promise<void>;
  onOpenProject: (projectId: string, dest: string) => Promise<void>;
}) {
  const inner = (
    <>
      <Pennant status={need.status} size={14} />
      <span className="needs-t">
        <b>{need.title}</b>
        <span>
          <span className="need-detail">{need.detail}</span>
          {need.projectName && <span className="need-proj">{need.projectName}</span>}
        </span>
      </span>
      <span className="need-cue" data-s={need.status}>{need.cue}</span>
    </>
  );
  if (need.to) {
    if (need.projectId && need.projectId !== activeProjectId) {
      return (
        <button type="button" className="need-row" onClick={() => void onOpenProject(need.projectId!, need.to!)}>
          {inner}
        </button>
      );
    }
    return (
      <Link className="need-row" to={need.to}>
        {inner}
      </Link>
    );
  }
  return (
    <button type="button" className="need-row" onClick={() => need.inspect && void onInspect(need.inspect)}>
      {inner}
    </button>
  );
}

export function NeedAction({
  need,
  primary,
  activeProjectId,
  onInspect,
  onOpenProject,
}: {
  need: Need;
  primary?: boolean;
  activeProjectId: string;
  onInspect: (id: string) => Promise<void>;
  onOpenProject: (projectId: string, dest: string) => Promise<void>;
}) {
  const cls = primary ? "btn pri" : "btn sm";
  if (need.to) {
    if (need.projectId && need.projectId !== activeProjectId) {
      return (
        <button type="button" className={cls} onClick={() => void onOpenProject(need.projectId!, need.to!)}>
          {need.action}
        </button>
      );
    }
    return <Link className={cls} to={need.to}>{need.action}</Link>;
  }
  return (
    <button type="button" className={cls} onClick={() => need.inspect && void onInspect(need.inspect)}>
      {need.action}
    </button>
  );
}
