export type LayoutNodeInput = {
  id: string;
  type: string;
  name: string;
  requestCount: number;
};

export type LayoutEdgeInput = {
  source: string;
  target: string;
  callCount: number;
};

export type PositionedNode<T extends LayoutNodeInput = LayoutNodeInput> = {
  node: T;
  depth: number;
  x: number;
  y: number;
  w: number;
  h: number;
};

export type ServiceMapLayout<T extends LayoutNodeInput = LayoutNodeInput> = {
  width: number;
  height: number;
  nodes: PositionedNode<T>[];
  positions: Map<string, PositionedNode<T>>;
};

export const NODE_W = 196;
export const NODE_H = 84;
const COL_GAP = 104;
const ROW_GAP = 28;
const PAD_X = 28;
const PAD_Y = 28;

/**
 * Deterministic left-to-right layered layout by call depth.
 * Handles cycles and disconnected nodes without ever hanging or overlapping.
 */
export function buildServiceMapLayout<T extends LayoutNodeInput>(nodes: T[], edges: LayoutEdgeInput[]): ServiceMapLayout<T> {
  if (nodes.length === 0) {
    return { width: 400, height: 180, nodes: [], positions: new Map() };
  }
  const byId = new Map<string, T>();
  const indeg = new Map<string, number>();
  const out = new Map<string, string[]>();
  for (const n of nodes) {
    byId.set(n.id, n);
    indeg.set(n.id, 0);
    out.set(n.id, []);
  }
  for (const e of edges) {
    if (!byId.has(e.source) || !byId.has(e.target) || e.source === e.target) continue;
    out.get(e.source)!.push(e.target);
    indeg.set(e.target, (indeg.get(e.target) ?? 0) + 1);
  }

  // BFS shortest-path depth from roots so cycles never push upstream services
  // past downstream dependencies.
  const depth = new Map<string, number>();
  const roots = nodes.filter((n) => (indeg.get(n.id) ?? 0) === 0).sort((a, b) => a.name.localeCompare(b.name));
  const queue: string[] = [];
  for (const r of roots) {
    depth.set(r.id, 0);
    queue.push(r.id);
  }
  while (queue.length > 0) {
    const id = queue.shift()!;
    const d = depth.get(id) ?? 0;
    for (const next of out.get(id) ?? []) {
      if (!depth.has(next)) {
        depth.set(next, d + 1);
        queue.push(next);
      }
    }
  }
  // Any remaining disconnected cycle nodes start at depth 0 (services) or rightmost (dependencies).
  let maxDepth = 0;
  for (const v of depth.values()) if (v > maxDepth) maxDepth = v;
  for (const n of nodes) {
    if (!depth.has(n.id)) {
      depth.set(n.id, n.type === "service" ? 0 : maxDepth + 1);
    }
  }
  // Align leaf external dependencies in the final column cleanly.
  let maxServiceDepth = 0;
  for (const n of nodes) {
    if (n.type === "service") {
      const d = depth.get(n.id) ?? 0;
      if (d > maxServiceDepth) maxServiceDepth = d;
    }
  }
  const targetDepDepth = Math.max(maxDepth, maxServiceDepth + 1);
  for (const n of nodes) {
    if (n.type !== "service" && (out.get(n.id)?.length ?? 0) === 0) {
      depth.set(n.id, targetDepDepth);
    }
  }

  const columns = new Map<number, T[]>();
  for (const n of nodes) {
    const d = depth.get(n.id) ?? 0;
    const list = columns.get(d);
    if (list) list.push(n);
    else columns.set(d, [n]);
  }
  const colKeys = [...columns.keys()].sort((a, b) => a - b);
  let maxRows = 1;
  for (const k of colKeys) {
    const col = columns.get(k)!;
    col.sort((a, b) => (b.requestCount - a.requestCount) || a.name.localeCompare(b.name));
    if (col.length > maxRows) maxRows = col.length;
  }

  const contentH = maxRows * NODE_H + (maxRows - 1) * ROW_GAP;
  const width = Math.max(720, PAD_X * 2 + colKeys.length * NODE_W + Math.max(0, colKeys.length - 1) * COL_GAP);
  const height = Math.max(240, PAD_Y * 2 + contentH);

  const positioned: PositionedNode<T>[] = [];
  const positions = new Map<string, PositionedNode<T>>();
  colKeys.forEach((colKey, colIdx) => {
    const col = columns.get(colKey)!;
    const colH = col.length * NODE_H + (col.length - 1) * ROW_GAP;
    const startY = PAD_Y + Math.max(0, (contentH - colH) / 2);
    const x = PAD_X + colIdx * (NODE_W + COL_GAP);
    col.forEach((node, rowIdx) => {
      const p: PositionedNode<T> = { node, depth: colKey, x, y: startY + rowIdx * (NODE_H + ROW_GAP), w: NODE_W, h: NODE_H };
      positioned.push(p);
      positions.set(node.id, p);
    });
  });

  return { width, height, nodes: positioned, positions };
}

/** Log-scale stroke width between 1.5px and 6px. */
export function edgeStrokeWidth(callCount: number): number {
  if (callCount <= 1) return 1.5;
  return Math.min(6, 1.5 + Math.log10(callCount) * 1.15);
}

/** Returns upstream and downstream reachable nodes for hover/selection path highlighting. */
export function connectedSubgraph(startId: string, edges: { source: string; target: string }[]): Set<string> {
  const keep = new Set<string>([startId]);
  const forward = new Map<string, string[]>();
  const back = new Map<string, string[]>();
  for (const e of edges) {
    if (!forward.has(e.source)) forward.set(e.source, []);
    forward.get(e.source)!.push(e.target);
    if (!back.has(e.target)) back.set(e.target, []);
    back.get(e.target)!.push(e.source);
  }
  const walk = (adj: Map<string, string[]>) => {
    const q = [startId];
    while (q.length > 0) {
      const cur = q.shift()!;
      for (const next of adj.get(cur) ?? []) {
        if (!keep.has(next)) {
          keep.add(next);
          q.push(next);
        }
      }
    }
  };
  walk(forward);
  walk(back);
  return keep;
}
