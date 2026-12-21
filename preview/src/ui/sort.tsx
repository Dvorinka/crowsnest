import { IconArrowDown, IconArrowUp, IconArrowsSort } from "@tabler/icons-react";
import { useMemo, useState, type CSSProperties, type ReactNode } from "react";

export type SortState = { key: string; dir: 1 | -1 };

/** Sort rows by a column; clicking the same column again flips the direction. */
export function useSort<T>(rows: T[], init: SortState, get: (row: T, key: string) => number | string) {
  const [sort, setSort] = useState(init);
  const sorted = useMemo(
    () =>
      [...rows].sort((a, b) => {
        const va = get(a, sort.key);
        const vb = get(b, sort.key);
        const c = typeof va === "number" && typeof vb === "number" ? (Number.isNaN(va) ? 1 : Number.isNaN(vb) ? -1 : va - vb) : String(va).localeCompare(String(vb));
        return c * sort.dir;
      }),
    // get is a pure lookup supplied inline; rows and sort decide the order
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [rows, sort],
  );
  const toggle = (key: string, first: 1 | -1 = -1) => setSort((s) => (s.key === key ? { key, dir: s.dir === 1 ? -1 : 1 } : { key, dir: first }));
  return { sorted, sort, toggle };
}

/** Column header that sorts. `first` is the direction a first click uses (numbers start high). */
export function SortTh({ k, sort, toggle, children, className, style, first = -1 }: { k: string; sort: SortState; toggle: (key: string, first?: 1 | -1) => void; children: ReactNode; className?: string; style?: CSSProperties; first?: 1 | -1 }) {
  const on = sort.key === k;
  return (
    <th scope="col" className={className} style={style} aria-sort={on ? (sort.dir === 1 ? "ascending" : "descending") : undefined}>
      <button type="button" className="sort-btn" data-on={on || undefined} onClick={() => toggle(k, first)}>
        {children}
        {on ? sort.dir === 1 ? <IconArrowUp size={12} /> : <IconArrowDown size={12} /> : <IconArrowsSort size={12} className="sort-idle" />}
      </button>
    </th>
  );
}
