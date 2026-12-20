# parking-sim

![screenshot](screenshot.png)

A small 3D simulator of a parking lot with EV charging. The simulation runs in Go and the browser just renders it with React Three Fiber.

Cars come in, take a ticket at the gate, find the closest free spot (A* on the lane graph), park, and then pay and leave. EVs go to the charging row. The chargers report OCPP-style statuses (Available / Preparing / Charging / Finishing), and charging slows down after 80% like a real DC charger.

## Running it

```bash
cd server && go run .          # http://localhost:8080
```

To work on the frontend with hot reload:

```bash
cd web
npm install
npm run dev                    # http://localhost:5173, proxies /api and /ws to :8080
```

`npm run build` puts the frontend in `web/dist`, and the Go server serves it from there. Add `?stats` to the URL to get an FPS counter.

Tests: `cd server && go test ./...`

## How it works

**Server**
- A single goroutine owns the simulation and ticks it every 100 ms. HTTP handlers don't touch the state directly: they send a function over a channel and wait for it to run, so there are no locks on the world state.
- Each tick the full state is marshalled and pushed to every WebSocket client. If a client is slow it just misses frames.
- Lanes are one-way (entry → aisles → exit), so cars never meet head-on. The only conflicts are merges, and there the older car goes first.
- A spot is reserved when the car passes the gate, and a car is only let in if a spot will be free for it.

**Client**
- The live state is kept in a zustand store, not in React state. The 3D components read it inside `useFrame`, so the scene doesn't re-render 10 times a second.
- All the cars are drawn with two `InstancedMesh`es (body + roof).
- The server only updates 10 times a second, so each car eases toward its latest position to look smooth at 60 fps.
- Click a car to see its remaining route, or click a spot or charger to inspect it.

**API**

| | |
|---|---|
| `GET /api/state` | current snapshot |
| `GET /api/spots?status=free` | spots, optionally filtered |
| `POST /api/vehicles` `{"ev": true}` | queue a car (202, or 409 if the queue is full) |
| `PATCH /api/config` | spawn rate, EV share, speed, pause |
| `POST /api/reset` | restart with a new seed |
| `GET /ws` | live updates |

## TODO

- real models made in Blender (glb + draco) instead of boxes
- send diffs instead of the full state each tick
- adapter layer to plug in real parking / charger backends (OCPP over websocket)
- record and replay a scenario
