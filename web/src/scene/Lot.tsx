import { useLayoutEffect, useMemo, useRef } from 'react';
import { useFrame } from '@react-three/fiber';
import { Html } from '@react-three/drei';
import * as THREE from 'three';
import { useSim } from '../store';
import type { Snapshot, Spot } from '../types';

const STATUS_COLOR = {
  free: new THREE.Color('#16a34a'),
  reserved: new THREE.Color('#eab308'),
  occupied: new THREE.Color('#dc2626'),
};
const EV_FREE = new THREE.Color('#2563eb');
const WHITE = new THREE.Color('#ffffff');

export const CHARGER_COLOR: Record<string, string> = {
  Available: '#22c55e',
  Preparing: '#eab308',
  Charging: '#22d3ee',
  Finishing: '#a855f7',
};

export function Lot() {
  const spots = useSim((s) => s.layout);
  if (!spots) return null;
  return (
    <group>
      <Ground />
      <SpotTiles spots={spots} />
      <SpotLines spots={spots} />
      <Chargers spots={spots} />
      <Barrier x={-23.4} gate="entryOpen" label="ENTRY" />
      <Barrier x={28.6} gate="exitOpen" label="EXIT · PAY" />
      <Trees />
    </group>
  );
}

function Ground() {
  return (
    <group>
      <mesh rotation-x={-Math.PI / 2} position-y={-0.03} receiveShadow>
        <planeGeometry args={[220, 220]} />
        <meshStandardMaterial color="#14532d" />
      </mesh>
      <mesh rotation-x={-Math.PI / 2} receiveShadow>
        <planeGeometry args={[46, 33]} />
        <meshStandardMaterial color="#334155" />
      </mesh>
      {/* entry and exit roads */}
      <mesh rotation-x={-Math.PI / 2} position={[-35, 0.002, 0]} receiveShadow>
        <planeGeometry args={[26, 5]} />
        <meshStandardMaterial color="#334155" />
      </mesh>
      <mesh rotation-x={-Math.PI / 2} position={[36, 0.002, 0]} receiveShadow>
        <planeGeometry args={[28, 5]} />
        <meshStandardMaterial color="#334155" />
      </mesh>
    </group>
  );
}

/** One InstancedMesh for all 48 spots; colours follow the live status. */
function SpotTiles({ spots }: { spots: Spot[] }) {
  const ref = useRef<THREE.InstancedMesh>(null!);
  const color = useMemo(() => new THREE.Color(), []);
  const last = useRef<{ snap: Snapshot | null; sel: unknown }>({ snap: null, sel: null });

  useLayoutEffect(() => {
    const o = new THREE.Object3D();
    spots.forEach((s, i) => {
      o.position.set(s.pos.x, 0.01, s.pos.z);
      o.rotation.set(-Math.PI / 2, 0, 0);
      o.updateMatrix();
      ref.current.setMatrixAt(i, o.matrix);
      ref.current.setColorAt(i, s.ev ? EV_FREE : STATUS_COLOR.free);
    });
    ref.current.instanceMatrix.needsUpdate = true;
  }, [spots]);

  useFrame(() => {
    const { snapshot, selected } = useSim.getState();
    if (!snapshot || (snapshot === last.current.snap && selected === last.current.sel)) return;
    last.current = { snap: snapshot, sel: selected };
    snapshot.spots.forEach((s, i) => {
      color.copy(s.ev && s.status === 'free' ? EV_FREE : STATUS_COLOR[s.status]);
      if (selected?.kind === 'spot' && selected.id === s.id) color.lerp(WHITE, 0.6);
      ref.current.setColorAt(i, color);
    });
    ref.current.instanceColor!.needsUpdate = true;
  });

  return (
    <instancedMesh
      ref={ref}
      args={[undefined, undefined, spots.length]}
      receiveShadow
      onClick={(e) => {
        e.stopPropagation();
        const spot = spots[e.instanceId ?? -1];
        if (spot) useSim.getState().select({ kind: 'spot', id: spot.id });
      }}
    >
      <planeGeometry args={[2.7, 4.7]} />
      <meshStandardMaterial transparent opacity={0.45} />
    </instancedMesh>
  );
}

function SpotLines({ spots }: { spots: Spot[] }) {
  const ref = useRef<THREE.InstancedMesh>(null!);
  useLayoutEffect(() => {
    const o = new THREE.Object3D();
    let i = 0;
    for (const s of spots) {
      for (const dx of [-1.5, 1.5]) {
        o.position.set(s.pos.x + dx, 0.02, s.pos.z);
        o.updateMatrix();
        ref.current.setMatrixAt(i++, o.matrix);
      }
    }
    ref.current.instanceMatrix.needsUpdate = true;
  }, [spots]);
  return (
    <instancedMesh ref={ref} args={[undefined, undefined, spots.length * 2]}>
      <boxGeometry args={[0.12, 0.02, 5]} />
      <meshBasicMaterial color="#e2e8f0" />
    </instancedMesh>
  );
}

/**
 * Charger posts. The selector returns a string, so this component re-renders
 * only when a charger status changes, not on every snapshot.
 */
function Chargers({ spots }: { spots: Spot[] }) {
  const evSpots = spots.filter((s) => s.ev);
  const statuses = useSim(
    (s) => s.snapshot?.spots.filter((x) => x.ev).map((x) => x.charger ?? 'Available').join('|') ?? '',
  ).split('|');

  return (
    <>
      {evSpots.map((s, i) => {
        const dir = Math.cos(s.heading) > 0 ? 1 : -1; // back of the spot
        const c = CHARGER_COLOR[statuses[i]] ?? '#64748b';
        return (
          <group key={s.id} position={[s.pos.x, 0, s.pos.z + dir * 2.75]}>
            <mesh position-y={0.8} castShadow>
              <boxGeometry args={[0.55, 1.6, 0.35]} />
              <meshStandardMaterial color="#e2e8f0" />
            </mesh>
            <mesh position={[0, 1.2, -dir * 0.18]}>
              <boxGeometry args={[0.38, 0.32, 0.02]} />
              <meshStandardMaterial color={c} emissive={c} emissiveIntensity={2} />
            </mesh>
          </group>
        );
      })}
      <Html position={[-9, 3, 15.5]} center className="label">⚡ EV CHARGING</Html>
    </>
  );
}

/** Barrier arm: the server says open/closed, the client only animates it. */
function Barrier({ x, gate, label }: { x: number; gate: 'entryOpen' | 'exitOpen'; label: string }) {
  const arm = useRef<THREE.Group>(null!);
  useFrame((_, dt) => {
    const open = useSim.getState().snapshot?.gates[gate] ?? false;
    const target = open ? -1.35 : 0;
    arm.current.rotation.x += (target - arm.current.rotation.x) * (1 - Math.exp(-dt * 8));
  });
  return (
    <group position={[x, 0, -2.8]}>
      <mesh position-y={0.6} castShadow>
        <boxGeometry args={[0.4, 1.2, 0.4]} />
        <meshStandardMaterial color="#f8fafc" />
      </mesh>
      <group ref={arm} position-y={1.1}>
        <mesh position-z={2.8} castShadow>
          <boxGeometry args={[0.12, 0.12, 5.4]} />
          <meshStandardMaterial color="#ef4444" />
        </mesh>
      </group>
      <Html position={[0, 3, 2.8]} center className="label">{label}</Html>
    </group>
  );
}

function Trees() {
  const trunks = useRef<THREE.InstancedMesh>(null!);
  const tops = useRef<THREE.InstancedMesh>(null!);
  const spots = useMemo(() => {
    const out: [number, number][] = [];
    for (let x = -21; x <= 21; x += 6) out.push([x, -19.5], [x, 19.5]);
    return out;
  }, []);
  useLayoutEffect(() => {
    const o = new THREE.Object3D();
    spots.forEach(([x, z], i) => {
      o.position.set(x, 0.6, z);
      o.updateMatrix();
      trunks.current.setMatrixAt(i, o.matrix);
      o.position.set(x, 2.3, z);
      o.updateMatrix();
      tops.current.setMatrixAt(i, o.matrix);
    });
    trunks.current.instanceMatrix.needsUpdate = tops.current.instanceMatrix.needsUpdate = true;
  }, [spots]);
  return (
    <>
      <instancedMesh ref={trunks} args={[undefined, undefined, spots.length]} castShadow>
        <cylinderGeometry args={[0.15, 0.2, 1.2]} />
        <meshStandardMaterial color="#78350f" />
      </instancedMesh>
      <instancedMesh ref={tops} args={[undefined, undefined, spots.length]} castShadow>
        <coneGeometry args={[1.1, 2.6, 7]} />
        <meshStandardMaterial color="#15803d" flatShading />
      </instancedMesh>
    </>
  );
}
