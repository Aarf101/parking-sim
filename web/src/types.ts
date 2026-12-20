// Mirrors the JSON sent by the Go server (sim.go).
export type Vec2 = { x: number; z: number };

export type CarState =
  | 'arriving' | 'at_gate' | 'to_spot' | 'parked' | 'plugging'
  | 'charging' | 'unplugging' | 'leaving' | 'paying' | 'exiting';

export interface Car {
  id: number;
  pos: Vec2;
  heading: number;
  state: CarState;
  ev: boolean;
  spotId?: string;
  soc?: number;
  targetSoc?: number;
  powerKW?: number;
  energyKWh?: number;
  parkedMin: number;
  fee?: number;
  path?: Vec2[];
}

export type SpotStatus = 'free' | 'reserved' | 'occupied';
export type ChargerStatus = 'Available' | 'Preparing' | 'Charging' | 'Finishing';

export interface Spot {
  id: string;
  pos: Vec2;
  heading: number;
  ev: boolean;
  status: SpotStatus;
  carId?: number;
  charger?: ChargerStatus;
}

export interface Stats {
  served: number;
  rejected: number;
  revenue: number;
  energyKWh: number;
  occupied: number;
  total: number;
  chargersBusy: number;
  chargers: number;
  inLot: number;
}

export interface Config {
  spawnPerMin: number;
  evShare: number;
  timeScale: number;
  speed: number;
  paused: boolean;
}

export interface Snapshot {
  t: number;
  cars: Car[];
  spots: Spot[];
  stats: Stats;
  config: Config;
  gates: { entryOpen: boolean; exitOpen: boolean };
  queue: number;
}

export type Selection = { kind: 'car'; id: number } | { kind: 'spot'; id: string } | null;
