import { IconCopy } from "@tabler/icons-react";

import { useApp } from "@/components/pennant/state";

/** Copies `text` and says so. Failure tells the user what to do instead. */
export function Copy({ text, label }: { text: string; label: string }) {
  const { toast } = useApp();
  return (
    <button
      type="button"
      className="icon-btn"
      aria-label={`Copy ${label}`}
      onClick={() => {
        void navigator.clipboard.writeText(text).then(
          () => toast(`Copied ${label}`),
          () => toast("Copy failed. Select the text and copy it by hand.", { tone: "warn" }),
        );
      }}
    >
      <IconCopy size={15} />
    </button>
  );
}
