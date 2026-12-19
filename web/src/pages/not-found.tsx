import { Link } from "react-router";

import { Mark } from "@/components/status";
import { Button } from "@/components/ui/button";

export function NotFound() {
  return (
    <div className="flex flex-col items-center py-24 text-center">
      <Mark className="size-12 text-muted-foreground/40" />
      <h1 className="mt-6 text-xl font-semibold">Nothing on the horizon</h1>
      <p className="mt-2 text-muted-foreground">This page does not exist in the mockup.</p>
      <Button className="mt-6" render={<Link to="/" />} nativeButton={false}>
        Back to overview
      </Button>
    </div>
  );
}
