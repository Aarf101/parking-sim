import { useState } from 'react';
import { api, useSim } from '../store';
import { CHARGER_COLOR } from '../scene/Lot';
import type { Snapshot } from '../types';

const STATE_LABEL: Record<string, string> = {
  arriving: 'Arriving',
  at_gate: 'At entry gate (ticket)',
  to_spot: 'Driving to spot',
  parked: 'Parked',
  plugging: 'Plugging in',
  charging: 'Charging',
  unplugging: 'Unplugging',
  leaving: 'Leaving',
  paying: 'Paying at exit',
  exiting: 'Exiting',
};

export function Hud() {
  const snap = useSim((s) => s.snapshot);
  const connected = useSim((s) => s.connected);
  const [error, setError] = useState<string | null>(null);

  const run = (p: Promise<unknown>) => {
    setError(null);
    p.catch((e: Error) => setError(e.message));
  };

  if (!snap) {
    return <div className="panel left">{connected ? 'Waiting for data…' : 'Connecting to simulation server on :8080…'}</div>;
  }
  const { stats, config } = snap;
  const occ = Math.round((stats.occupied / stats.total) * 100);

  return (
    <>
      <div className="panel left">
        <h1>Smart Parking &amp; EV Charging</h1>
        <div className="sub">
          <span className={`dot ${connected ? 'on' : ''}`} /> {connected ? 'live · 10 Hz WebSocket' : 'reconnecting…'} · sim{' '}
          {formatClock(snap.t, config.timeScale)}
        </div>

        <div className="kpis">
          <Kpi label="Occupancy" value={`${occ}%`} hint={`${stats.occupied}/${stats.total} spots`} />
          <Kpi label="Chargers busy" value={`${stats.chargersBusy}/${stats.chargers}`} />
          <Kpi label="Cars in lot" value={stats.inLot} hint={snap.queue ? `${snap.queue} queued` : undefined} />
          <Kpi label="Energy" value={`${stats.energyKWh.toFixed(0)} kWh`} />
          <Kpi label="Revenue" value={`€${stats.revenue.toFixed(2)}`} />
          <Kpi label="Served / turned away" value={`${stats.served} / ${stats.rejected}`} />
        </div>

        <div className="buttons">
          <button onClick={() => run(api.addVehicle(false))}>+ Car</button>
          <button onClick={() => run(api.addVehicle(true))}>+ EV</button>
          <button onClick={() => run(api.setConfig({ paused: !config.paused }))}>{config.paused ? '▶ Resume' : '⏸ Pause'}</button>
          <button onClick={() => run(api.reset())}>Reset</button>
        </div>
        {error && <div className="error">{error}</div>}

        <Slider label="Arrivals / min" value={config.spawnPerMin} min={0} max={60} step={1}
          onChange={(v) => run(api.setConfig({ spawnPerMin: v }))} />
        <Slider label="EV share" value={config.evShare} min={0} max={1} step={0.05} format={(v) => `${Math.round(v * 100)}%`}
          onChange={(v) => run(api.setConfig({ evShare: v }))} />
        <Slider label="Sim speed" value={config.speed} min={0.25} max={4} step={0.25} format={(v) => `×${v}`}
          onChange={(v) => run(api.setConfig({ speed: v }))} />
      </div>

      <div className="panel right">
        <Selected snap={snap} />
        <h2>Charging stations</h2>
        {snap.spots.filter((s) => s.ev).map((s) => {
          const car = snap.cars.find((c) => c.id === s.carId);
          return (
            <div key={s.id} className="charger" onClick={() => useSim.getState().select({ kind: 'spot', id: s.id })}>
              <span className="cid">{s.id}</span>
              <span className="badge" style={{ background: CHARGER_COLOR[s.charger ?? 'Available'] }}>{s.charger}</span>
              {car?.soc !== undefined && car.ev && (
                <div className="bar"><div style={{ width: `${car.soc * 100}%` }} /><span>{Math.round(car.soc * 100)}% · {car.powerKW?.toFixed(0) ?? 0} kW</span></div>
              )}
            </div>
          );
        })}
      </div>

      <div className="legend">
        <span><i style={{ background: '#16a34a' }} />free</span>
        <span><i style={{ background: '#2563eb' }} />free EV spot</span>
        <span><i style={{ background: '#eab308' }} />reserved</span>
        <span><i style={{ background: '#dc2626' }} />occupied</span>
        <span><i style={{ background: '#22d3ee' }} />electric car</span>
        <span className="hint">click a car or a spot · drag to orbit · scroll to zoom</span>
      </div>
    </>
  );
}

function Selected({ snap }: { snap: Snapshot }) {
  const sel = useSim((s) => s.selected);
  if (!sel) return <p className="muted">Select a car or a spot to inspect it.</p>;

  const spot = sel.kind === 'spot' ? snap.spots.find((s) => s.id === sel.id) : undefined;
  const carId = sel.kind === 'car' ? sel.id : spot?.carId;
  const car = snap.cars.find((c) => c.id === carId);

  return (
    <div className="selected">
      {spot && (
        <>
          <h2>Spot {spot.id}{spot.ev ? ' ⚡' : ''}</h2>
          <Row k="Status" v={spot.status} />
          {spot.ev && <Row k="Charger (OCPP)" v={spot.charger ?? '-'} />}
        </>
      )}
      {car ? (
        <>
          <h2>Car #{car.id}{car.ev ? ' · EV' : ''}</h2>
          <Row k="State" v={STATE_LABEL[car.state] ?? car.state} />
          {car.spotId && <Row k="Spot" v={car.spotId} />}
          {car.parkedMin > 0 && <Row k="Parked" v={`${Math.round(car.parkedMin)} min`} />}
          {car.ev && car.soc !== undefined && <Row k="Battery" v={`${Math.round(car.soc * 100)}% → ${Math.round((car.targetSoc ?? 0) * 100)}%`} />}
          {!!car.powerKW && <Row k="Power" v={`${car.powerKW.toFixed(1)} kW`} />}
          {!!car.energyKWh && <Row k="Energy" v={`${car.energyKWh.toFixed(1)} kWh`} />}
          {!!car.fee && <Row k="Fee" v={`€${car.fee.toFixed(2)}`} />}
          {!!car.path?.length && <p className="muted">Blue line = remaining A* route</p>}
        </>
      ) : sel.kind === 'car' ? (
        <p className="muted">Car #{sel.id} has left the parking.</p>
      ) : null}
    </div>
  );
}

function Kpi({ label, value, hint }: { label: string; value: string | number; hint?: string }) {
  return (
    <div className="kpi">
      <div className="kl">{label}</div>
      <div className="kv">{value}</div>
      {hint && <div className="kh">{hint}</div>}
    </div>
  );
}

function Row({ k, v }: { k: string; v: string }) {
  return <div className="row"><span>{k}</span><b>{v}</b></div>;
}

function Slider(props: {
  label: string; value: number; min: number; max: number; step: number;
  format?: (v: number) => string; onChange: (v: number) => void;
}) {
  return (
    <label className="slider">
      <span>{props.label} <b>{props.format ? props.format(props.value) : props.value}</b></span>
      <input type="range" min={props.min} max={props.max} step={props.step} value={props.value}
        onChange={(e) => props.onChange(Number(e.target.value))} />
    </label>
  );
}

function formatClock(t: number, timeScale: number) {
  const simSeconds = t * timeScale;
  const h = Math.floor(simSeconds / 3600) % 24;
  const m = Math.floor(simSeconds / 60) % 60;
  return `${String(8 + h).padStart(2, '0')}:${String(m).padStart(2, '0')}`;
}
