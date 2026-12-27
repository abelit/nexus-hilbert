import { createContext, useContext, useSyncExternalStore } from 'react';

// A tiny per-canvas external store for selection, focus and search.
//
// Node and edge components subscribe with useSyncExternalStore and read a
// primitive flag string, so changing the focused node or typing a search term
// updates only the flags that actually changed. The canvas itself re-renders
// without rebuilding node data or re-running the layout.

export type CanvasFocusSnapshot = {
  selectedID: number | null;
  focusedID: number | null;
  neighborIDs: ReadonlySet<number>;
  searchActive: boolean;
  searchMatches: ReadonlySet<number>;
  labelsVisible: boolean;
};

export type CanvasStateStore = {
  getSnapshot(): CanvasFocusSnapshot;
  subscribe(listener: () => void): () => void;
  update(patch: Partial<CanvasFocusSnapshot>): void;
  nodeFlags(id: number): string;
  edgeFlags(from: number, to: number): string;
};

const EMPTY = new Set<number>();

export function createCanvasStateStore(): CanvasStateStore {
  let snapshot: CanvasFocusSnapshot = {
    selectedID: null,
    focusedID: null,
    neighborIDs: EMPTY,
    searchActive: false,
    searchMatches: EMPTY,
    labelsVisible: true,
  };
  const listeners = new Set<() => void>();
  return {
    getSnapshot: () => snapshot,
    subscribe: (listener) => {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    update: (patch) => {
      snapshot = { ...snapshot, ...patch };
      for (const listener of listeners) listener();
    },
    nodeFlags: (id) => {
      const selected = snapshot.selectedID === id;
      const focused = snapshot.focusedID === id;
      const hit = snapshot.searchActive && snapshot.searchMatches.has(id);
      const dimmed = snapshot.searchActive
        ? !hit
        : snapshot.focusedID !== null && !snapshot.neighborIDs.has(id);
      const connected = snapshot.focusedID !== null && snapshot.neighborIDs.has(id);
      return `${selected ? 1 : 0}${focused ? 1 : 0}${dimmed ? 1 : 0}${hit ? 1 : 0}${connected ? 1 : 0}`;
    },
    edgeFlags: (from, to) => {
      const focused = snapshot.focusedID;
      const connected = focused !== null && (focused === from || focused === to);
      const dimmed = snapshot.searchActive
        ? true
        : focused !== null && !connected;
      return `${connected ? 1 : 0}${dimmed ? 1 : 0}`;
    },
  };
}

export const CanvasStateContext = createContext<CanvasStateStore | null>(null);

export function useCanvasStateStore(): CanvasStateStore {
  const store = useContext(CanvasStateContext);
  if (!store) throw new Error('useCanvasStateStore must be used inside TopologyCanvas');
  return store;
}

export function useNodeFlags(id: number): { selected: boolean; focused: boolean; dimmed: boolean; hit: boolean } {
  const store = useCanvasStateStore();
  const flags = useSyncExternalStore(
    store.subscribe,
    () => store.nodeFlags(id),
    () => store.nodeFlags(id),
  );
  return {
    selected: flags[0] === '1',
    focused: flags[1] === '1',
    dimmed: flags[2] === '1',
    hit: flags[3] === '1',
  };
}

export function useEdgeFlags(from: number, to: number): { connected: boolean; dimmed: boolean } {
  const store = useCanvasStateStore();
  const flags = useSyncExternalStore(
    store.subscribe,
    () => store.edgeFlags(from, to),
    () => store.edgeFlags(from, to),
  );
  return { connected: flags[0] === '1', dimmed: flags[1] === '1' };
}

export function useEdgeLabelsVisible(): boolean {
  const store = useCanvasStateStore();
  return useSyncExternalStore(
    store.subscribe,
    () => (store.getSnapshot().labelsVisible ? '1' : '0'),
    () => (store.getSnapshot().labelsVisible ? '1' : '0'),
  ) === '1';
}
