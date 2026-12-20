import { useLayoutEffect, useMemo, useRef } from 'react';
import { useFrame, type ThreeEvent } from '@react-three/fiber';
import { Line } from '@react-three/drei';
import * as THREE from 'three';
import { useSim } from '../store';

const MAX_CARS = 128;

// Smoothed positions shown on screen, by car id. The server ticks at 10 Hz;
// we render at 60 fps by easing each car toward its latest server position.
export const display = new Map<number, { x: number; z: number; h: number }>();

const PALETTE = ['#e2e8f0', '#94a3b8', '#f97316', '#eab308', '#a855f7', '#ef4444', '#3b82f6'].map(
  (c) => new THREE.Color(c),
);
const EV_COLOR = new THREE.Color('#22d3ee');
const HIGHLIGHT = new THREE.Color('#ffffff');

function angleDelta(target: number, current: number) {
  let d = target - current;
  while (d > Math.PI) d -= 2 * Math.PI;
  while (d < -Math.PI) d += 2 * Math.PI;
  return d;
}

/**
 * All cars are drawn with two InstancedMeshes (body + cabin):
 * 2 draw calls whether there are 5 cars or 500.
 */
export function Cars() {
  const body = useRef<THREE.InstancedMesh>(null!);
  const cabin = useRef<THREE.InstancedMesh>(null!);
  const tmp = useMemo(() => new THREE.Object3D(), []);
  const color = useMemo(() => new THREE.Color(), []);

  useLayoutEffect(() => {
    // Create the instanceColor buffer before the first render so the shader compiles with it.
    for (let i = 0; i < MAX_CARS; i++) body.current.setColorAt(i, PALETTE[0]);
    body.current.count = 0;
    cabin.current.count = 0;
  }, []);

  useFrame((_, dt) => {
    const { snapshot, selected } = useSim.getState();
    if (!snapshot) return;
    const k = 1 - Math.exp(-dt * 12);
    const alive = new Set<number>();
    const n = Math.min(snapshot.cars.length, MAX_CARS);

    for (let i = 0; i < n; i++) {
      const c = snapshot.cars[i];
      alive.add(c.id);
      let d = display.get(c.id);
      if (!d) {
        d = { x: c.pos.x, z: c.pos.z, h: c.heading };
        display.set(c.id, d);
      }
      d.x += (c.pos.x - d.x) * k;
      d.z += (c.pos.z - d.z) * k;
      d.h += angleDelta(c.heading, d.h) * k;

      tmp.position.set(d.x, 0.55, d.z);
      tmp.rotation.set(0, d.h, 0);
      tmp.updateMatrix();
      body.current.setMatrixAt(i, tmp.matrix);

      tmp.translateY(0.6);
      tmp.translateZ(-0.3);
      tmp.updateMatrix();
      cabin.current.setMatrixAt(i, tmp.matrix);

      color.copy(c.ev ? EV_COLOR : PALETTE[c.id % PALETTE.length]);
      if (selected?.kind === 'car' && selected.id === c.id) color.lerp(HIGHLIGHT, 0.6);
      body.current.setColorAt(i, color);
    }
    for (const id of display.keys()) if (!alive.has(id)) display.delete(id);

    body.current.count = cabin.current.count = n;
    body.current.instanceMatrix.needsUpdate = true;
    cabin.current.instanceMatrix.needsUpdate = true;
    body.current.instanceColor!.needsUpdate = true;
    // Instances move every frame: drop the cached bounds so raycasting (clicks) stays correct.
    body.current.boundingSphere = null;
  });

  const onClick = (e: ThreeEvent<MouseEvent>) => {
    e.stopPropagation();
    const car = useSim.getState().snapshot?.cars[e.instanceId ?? -1];
    if (car) useSim.getState().select({ kind: 'car', id: car.id });
  };

  return (
    <>
      <instancedMesh ref={body} args={[undefined, undefined, MAX_CARS]} castShadow frustumCulled={false} onClick={onClick}>
        <boxGeometry args={[1.8, 0.7, 4.2]} />
        <meshStandardMaterial roughness={0.4} metalness={0.3} />
      </instancedMesh>
      <instancedMesh ref={cabin} args={[undefined, undefined, MAX_CARS]} castShadow frustumCulled={false}>
        <boxGeometry args={[1.55, 0.55, 2.2]} />
        <meshStandardMaterial color="#0f172a" roughness={0.1} metalness={0.6} />
      </instancedMesh>
    </>
  );
}

/** Remaining A* route of the selected car, straight from the server. */
export function SelectedPath() {
  const car = useSim((s) =>
    s.selected?.kind === 'car' ? s.snapshot?.cars.find((c) => c.id === (s.selected as { id: number }).id) : undefined,
  );
  if (!car?.path?.length) return null;
  const points = [car.pos, ...car.path].map((p) => [p.x, 0.15, p.z] as [number, number, number]);
  return <Line points={points} color="#38bdf8" lineWidth={3} />;
}
