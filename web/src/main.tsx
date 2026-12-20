import { StrictMode, useEffect } from 'react';
import { createRoot } from 'react-dom/client';
import { Canvas } from '@react-three/fiber';
import { OrbitControls, Stats } from '@react-three/drei';
import { connect, useSim } from './store';
import { Lot } from './scene/Lot';
import { Cars, SelectedPath } from './scene/Cars';
import { Hud } from './ui/Hud';
import './styles.css';

const showStats = new URLSearchParams(location.search).has('stats');

function App() {
  useEffect(connect, []);
  return (
    <>
      <Canvas
        shadows
        dpr={[1, 2]}
        camera={{ position: [0, 42, 46], fov: 45 }}
        onPointerMissed={() => useSim.getState().select(null)}
      >
        <color attach="background" args={['#0b1220']} />
        <fog attach="fog" args={['#0b1220', 110, 200]} />
        <hemisphereLight args={['#dbeafe', '#14532d', 1.2]} />
        <directionalLight
          position={[30, 50, 20]}
          intensity={2.4}
          castShadow
          shadow-mapSize={[2048, 2048]}
          shadow-camera-left={-55}
          shadow-camera-right={55}
          shadow-camera-top={55}
          shadow-camera-bottom={-55}
        />
        <Lot />
        <Cars />
        <SelectedPath />
        <OrbitControls makeDefault maxPolarAngle={Math.PI / 2.15} minDistance={12} maxDistance={140} />
        {showStats && <Stats />}
      </Canvas>
      <Hud />
    </>
  );
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
