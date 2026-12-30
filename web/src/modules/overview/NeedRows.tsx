import { Link } from "react-router";
import { Pennant } from "@/components/pennant/kit";
import { useApp } from "@/components/pennant/state";
import type { Need } from "./helpers";

export function NeedRow({ need }: { need: Need }) {
  const { inspect } = useApp();
  const inner = (
    <>
      <Pennant status={need.status} size={16} />
      <span className="needs-t">
        <b>{need.name}</b>
        <span><span className="need-detail">{need.detail}</span></span>
      </span>
      <span className="need-cue" data-s={need.status}>{need.cue}</span>
    </>
  );
  return need.to ? <Link className="need-row" to={need.to}>{inner}</Link> :
    <button type="button" className="need-row" onClick={() => need.inspect && inspect(need.inspect)}>{inner}</button>;
}
