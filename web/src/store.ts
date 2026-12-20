import { create } from 'zustand';
import type { Config, Selection, Snapshot, Spot } from './types';

interface SimStore {
  snapshot: Snapshot | null;
  layout: Spot[] | null; // static geometry, taken from the first snapshot
  connected: boolean;
  selected: Selection;
  select: (s: Selection) => void;
}

// Live data lives here, outside React. The 3D scene reads it with
// useSim.getState() inside useFrame, so 10 updates/s never re-render the scene.
export const useSim = create<SimStore>((set) => ({
  snapshot: null,
  layout: null,
  connected: false,
  selected: null,
  select: (selected) => set({ selected }),
}));

let started = false;

export function connect() {
  if (started) return; // React StrictMode mounts twice in dev
  started = true;
  let retry = 0;
  const proto = location.protocol === 'https:' ? 'wss' : 'ws';

  const open = () => {
    const ws = new WebSocket(`${proto}://${location.host}/ws`);
    ws.onopen = () => {
      retry = 0;
      useSim.setState({ connected: true });
    };
    ws.onmessage = (e) => {
      const snapshot: Snapshot = JSON.parse(e.data);
      useSim.setState((s) => ({ snapshot, layout: s.layout ?? snapshot.spots }));
    };
    ws.onclose = () => {
      useSim.setState({ connected: false });
      setTimeout(open, Math.min(5000, 500 * 2 ** retry++)); // exponential backoff
    };
  };
  open();
}

async function call<T>(method: string, url: string, body?: unknown): Promise<T> {
  const res = await fetch(url, {
    method,
    headers: body ? { 'Content-Type': 'application/json' } : undefined,
    body: body ? JSON.stringify(body) : undefined,
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error ?? res.statusText);
  return data as T;
}

export const api = {
  addVehicle: (ev: boolean) => call<{ queued: number }>('POST', '/api/vehicles', { ev }),
  setConfig: (patch: Partial<Config>) => call<Config>('PATCH', '/api/config', patch),
  reset: () => fetch('/api/reset', { method: 'POST' }),
};
