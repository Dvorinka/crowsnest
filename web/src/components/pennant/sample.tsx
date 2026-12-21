import { IconFlask } from "@tabler/icons-react";
import { Link } from "react-router";
import { moduleById, type ModuleId } from "@/lib/modules";

/** Small tag on anything that comes from sample data. */
export function SampleTag() {
  return (
    <span className="sample-tag" title="Sample data: this module is not connected to the API yet">
      <IconFlask size={12} />
      Sample
    </span>
  );
}

/** One line at the top of a screen whose module is not connected yet. Honest about what you are looking at. */
export function SampleNote({ module }: { module: ModuleId }) {
  const m = moduleById[module];
  return (
    <div className="sample-note" role="note">
      <IconFlask size={15} />
      <span>
        <b>Sample data.</b> {m.label} is not connected to the API yet{m.phase ? ` (roadmap ${m.phase})` : ""}; this screen shows how it will work.
      </span>
      <Link to="/integrations">See how to connect</Link>
    </div>
  );
}
