package main

import (
	"errors"
	"math"
	"math/rand"
)

const (
	driveSpeed  = 7.0  // m/s in the aisles
	parkSpeed   = 2.5  // m/s when entering or leaving a spot
	followDist  = 5.5  // keep this gap to the car ahead
	chargerKW   = 50.0 // DC charger
	pricePerH   = 2.0  // EUR per parked hour
	pricePerKWh = 0.45 // EUR per kWh delivered
	maxQueue    = 8
)

// Car lifecycle (state machine):
//
//	arriving -> at_gate -> to_spot -> parked ---------------------------> leaving -> paying -> exiting -> gone
//	                               \-> plugging -> charging -> unplugging -/
type CarState string

const (
	Arriving   CarState = "arriving"
	AtGate     CarState = "at_gate"
	ToSpot     CarState = "to_spot"
	Parked     CarState = "parked"
	Plugging   CarState = "plugging"
	Charging   CarState = "charging"
	Unplugging CarState = "unplugging"
	Leaving    CarState = "leaving"
	Paying     CarState = "paying"
	Exiting    CarState = "exiting"
	Gone       CarState = "gone"
)

type waypoint struct {
	P       Vec2
	Slow    bool // manoeuvring in or out of a spot
	Reverse bool // reversing out of a spot
	Free    bool // on arrival, release the spot
}

type Car struct {
	ID        int      `json:"id"`
	Pos       Vec2     `json:"pos"`
	Heading   float64  `json:"heading"`
	State     CarState `json:"state"`
	EV        bool     `json:"ev"`
	SpotID    string   `json:"spotId,omitempty"`
	SoC       float64  `json:"soc,omitempty"`
	TargetSoC float64  `json:"targetSoc,omitempty"`
	PowerKW   float64  `json:"powerKW,omitempty"`
	EnergyKWh float64  `json:"energyKWh,omitempty"`
	ParkedMin float64  `json:"parkedMin"`
	Fee       float64  `json:"fee,omitempty"`
	Path      []Vec2   `json:"path,omitempty"` // remaining route, filled for snapshots

	route      []waypoint
	wait       float64
	dwellMin   float64
	batteryKWh float64
	spot       *Spot
}

type Config struct {
	SpawnPerMin float64 `json:"spawnPerMin"` // arrivals per minute
	EVShare     float64 `json:"evShare"`     // 0..1
	TimeScale   float64 `json:"timeScale"`   // simulated seconds per second while parked/charging
	Speed       float64 `json:"speed"`       // global multiplier
	Paused      bool    `json:"paused"`
}

func DefaultConfig() Config {
	return Config{SpawnPerMin: 20, EVShare: 0.35, TimeScale: 60, Speed: 1}
}

type Stats struct {
	Served       int     `json:"served"`
	Rejected     int     `json:"rejected"`
	Revenue      float64 `json:"revenue"`
	EnergyKWh    float64 `json:"energyKWh"`
	Occupied     int     `json:"occupied"`
	Total        int     `json:"total"`
	ChargersBusy int     `json:"chargersBusy"`
	Chargers     int     `json:"chargers"`
	InLot        int     `json:"inLot"`
}

type Gates struct {
	EntryOpen bool `json:"entryOpen"`
	ExitOpen  bool `json:"exitOpen"`
}

type Snapshot struct {
	T      float64 `json:"t"`
	Cars   []*Car  `json:"cars"`
	Spots  []*Spot `json:"spots"`
	Stats  Stats   `json:"stats"`
	Config Config  `json:"config"`
	Gates  Gates   `json:"gates"`
	Queue  int     `json:"queue"`
}

var ErrQueueFull = errors.New("entry queue is full")

// Sim is the authoritative state. It is NOT safe for concurrent use:
// a single goroutine (the engine loop) owns it.
type Sim struct {
	lot      *Lot
	cars     []*Car
	pending  []bool // queued arrivals (true = EV)
	nextID   int
	rng      *rand.Rand
	cfg      Config
	stats    Stats
	spawnAcc float64
	clock    float64
}

func NewSim(seed int64) *Sim {
	return &Sim{lot: NewLot(), rng: rand.New(rand.NewSource(seed)), cfg: DefaultConfig(), nextID: 1}
}

func (s *Sim) Enqueue(ev bool) error {
	if len(s.pending) >= maxQueue {
		return ErrQueueFull
	}
	s.pending = append(s.pending, ev)
	return nil
}

// Step advances the world by realDt seconds of wall time.
func (s *Sim) Step(realDt float64) {
	if s.cfg.Paused {
		return
	}
	dt := realDt * s.cfg.Speed
	s.clock += dt

	s.spawnAcc += dt * s.cfg.SpawnPerMin / 60
	for s.spawnAcc >= 1 {
		s.spawnAcc--
		if err := s.Enqueue(s.rng.Float64() < s.cfg.EVShare); err != nil {
			s.stats.Rejected++
		}
	}
	s.admit()

	for _, c := range s.cars {
		s.stepCar(c, dt)
	}
	alive := s.cars[:0]
	for _, c := range s.cars {
		if c.State != Gone {
			alive = append(alive, c)
		}
	}
	s.cars = alive
}

// admit lets the next queued car in when the entrance is clear.
// Admission control: only admit if a spot will be free for it at the gate,
// so two cars can never be promised the same spot.
func (s *Sim) admit() {
	if len(s.pending) == 0 {
		return
	}
	entry := s.lot.pos(s.lot.Entry)
	for _, c := range s.cars {
		if c.Pos.Sub(entry).Len() < followDist+1.5 {
			return
		}
	}
	ev := s.pending[0]
	s.pending = s.pending[1:]

	free, waiting := 0, 0
	for _, sp := range s.lot.Spots {
		if sp.Status == SpotFree {
			free++
		}
	}
	for _, c := range s.cars {
		if c.State == Arriving || c.State == AtGate {
			waiting++
		}
	}
	if free-waiting <= 0 {
		s.stats.Rejected++ // lot full: turned away
		return
	}

	c := &Car{
		ID:    s.nextID,
		Pos:   entry,
		State: Arriving,
		EV:    ev,
		route: []waypoint{{P: s.lot.pos(s.lot.Gate)}},
	}
	c.Heading = math.Pi / 2
	s.nextID++
	if ev {
		c.batteryKWh = 40 + s.rng.Float64()*40
		c.SoC = 0.1 + s.rng.Float64()*0.4
		c.TargetSoC = 0.8 + s.rng.Float64()*0.15
	}
	c.dwellMin = 20 + s.rng.Float64()*130
	s.cars = append(s.cars, c)
}

func (s *Sim) stepCar(c *Car, dt float64) {
	simMin := dt * s.cfg.TimeScale / 60

	switch c.State {
	case Arriving:
		if s.drive(c, dt) {
			c.State, c.wait = AtGate, 1.2 // ticket / plate recognition
		}

	case AtGate:
		if c.wait -= dt; c.wait > 0 {
			return
		}
		sp := s.pickSpot(c.EV)
		if sp == nil { // admission control makes this unreachable; retry anyway
			c.wait = 1
			return
		}
		sp.Status, sp.CarID = SpotReserved, c.ID
		c.spot, c.SpotID = sp, sp.ID
		c.route = s.routeTo(sp)
		c.State = ToSpot

	case ToSpot:
		if s.drive(c, dt) {
			c.spot.Status = SpotOccupied
			c.Heading = c.spot.Heading
			if c.EV && c.spot.EV {
				c.State, c.wait = Plugging, 1.5
				c.spot.Charger = ChargerPreparing
			} else {
				c.State = Parked
			}
		}

	case Parked:
		c.ParkedMin += simMin
		if c.ParkedMin >= c.dwellMin {
			s.leave(c)
		}

	case Plugging:
		c.ParkedMin += simMin
		if c.wait -= dt; c.wait <= 0 {
			c.State = Charging
			c.spot.Charger = ChargerCharging
		}

	case Charging:
		c.ParkedMin += simMin
		c.PowerKW = ChargePower(c.SoC, chargerKW)
		e := c.PowerKW * simMin / 60
		c.SoC = math.Min(1, c.SoC+e/c.batteryKWh)
		c.EnergyKWh += e
		s.stats.EnergyKWh += e
		if c.SoC >= c.TargetSoC {
			c.PowerKW = 0
			c.State, c.wait = Unplugging, 1.5
			c.spot.Charger = ChargerFinishing
		}

	case Unplugging:
		if c.wait -= dt; c.wait <= 0 {
			s.leave(c)
		}

	case Leaving:
		if s.drive(c, dt) {
			c.State, c.wait = Paying, 1.5
			c.Fee = math.Round((pricePerH*c.ParkedMin/60+pricePerKWh*c.EnergyKWh)*100) / 100
		}

	case Paying:
		if c.wait -= dt; c.wait > 0 {
			return
		}
		s.stats.Served++
		s.stats.Revenue += c.Fee
		c.route = []waypoint{{P: s.lot.pos(s.lot.Exit)}}
		c.State = Exiting

	case Exiting:
		if s.drive(c, dt) {
			c.State = Gone
		}
	}
}

// ChargePower models a DC charging curve: full power up to 80% SoC,
// then a linear taper (constant-voltage phase), never below 10%.
func ChargePower(soc, maxKW float64) float64 {
	if soc < 0.8 {
		return maxKW
	}
	return maxKW * math.Max(0.1, (1-soc)/0.2)
}

// pickSpot: closest free spot by driving distance. EVs prefer chargers,
// other cars avoid them unless nothing else is left.
func (s *Sim) pickSpot(ev bool) *Spot {
	var best, fallback *Spot
	for _, sp := range s.lot.Spots {
		if sp.Status != SpotFree {
			continue
		}
		if sp.EV == ev {
			if best == nil || sp.cost < best.cost {
				best = sp
			}
		} else if fallback == nil || sp.cost < fallback.cost {
			fallback = sp
		}
	}
	if best != nil {
		return best
	}
	return fallback
}

func (s *Sim) routeTo(sp *Spot) []waypoint {
	var r []waypoint
	for _, n := range s.lot.G.AStar(s.lot.Gate, sp.node)[1:] {
		r = append(r, waypoint{P: s.lot.pos(n)})
	}
	return append(r, waypoint{P: sp.Pos, Slow: true})
}

func (s *Sim) leave(c *Car) {
	r := []waypoint{{P: s.lot.pos(c.spot.node), Slow: true, Reverse: true, Free: true}}
	for _, n := range s.lot.G.AStar(c.spot.node, s.lot.ExitGate)[1:] {
		r = append(r, waypoint{P: s.lot.pos(n)})
	}
	c.route = r
	c.State = Leaving
}

func (s *Sim) freeSpot(c *Car) {
	sp := c.spot
	sp.Status, sp.CarID = SpotFree, 0
	if sp.EV {
		sp.Charger = ChargerAvailable
	}
	c.spot, c.SpotID = nil, ""
}

// drive moves the car along its route. Returns true when the route is done.
func (s *Sim) drive(c *Car, dt float64) bool {
	if len(c.route) == 0 {
		return true
	}
	if s.blocked(c) {
		return false
	}
	budget := dt
	for budget > 0 && len(c.route) > 0 {
		wp := c.route[0]
		speed := driveSpeed
		if wp.Slow {
			speed = parkSpeed
		}
		d := wp.P.Sub(c.Pos)
		l := d.Len()
		if l > 1e-6 {
			h := math.Atan2(d.X, d.Z)
			if wp.Reverse {
				h += math.Pi
			}
			c.Heading = wrapAngle(h)
		}
		if speed*budget >= l {
			c.Pos = wp.P
			budget -= l / speed
			c.route = c.route[1:]
			if wp.Free {
				s.freeSpot(c)
			}
			continue
		}
		c.Pos = c.Pos.Add(d.Scale(speed * budget / l))
		budget = 0
	}
	return len(c.route) == 0
}

// blocked: is there a moving car right in front of c? If two cars block
// each other (e.g. merging at a junction), the older car (lower id) goes.
func (s *Sim) blocked(c *Car) bool {
	for _, o := range s.cars {
		if o == c || !o.onRoad() {
			continue
		}
		if ahead(c, o) && !(ahead(o, c) && c.ID < o.ID) {
			return true
		}
	}
	return false
}

func (c *Car) onRoad() bool {
	switch c.State {
	case Parked, Plugging, Charging, Unplugging, Gone:
		return false
	}
	return true
}

func ahead(c, o *Car) bool {
	if len(c.route) == 0 {
		return false
	}
	dir := c.route[0].P.Sub(c.Pos)
	dl := dir.Len()
	rel := o.Pos.Sub(c.Pos)
	rl := rel.Len()
	if dl < 1e-6 || rl < 1e-6 || rl > followDist {
		return false
	}
	return rel.Dot(dir)/(rl*dl) > 0.85
}

func wrapAngle(a float64) float64 {
	for a > math.Pi {
		a -= 2 * math.Pi
	}
	for a <= -math.Pi {
		a += 2 * math.Pi
	}
	return a
}

// Snapshot is built inside the engine goroutine and marshalled there,
// so readers never touch live state.
func (s *Sim) Snapshot() Snapshot {
	st := s.stats
	st.Total = len(s.lot.Spots)
	st.InLot = len(s.cars)
	entry, exit := s.lot.pos(s.lot.Gate), s.lot.pos(s.lot.ExitGate)
	var gates Gates
	for _, sp := range s.lot.Spots {
		if sp.Status != SpotFree {
			st.Occupied++
		}
		if sp.EV {
			st.Chargers++
			if sp.Charger == ChargerCharging {
				st.ChargersBusy++
			}
		}
	}
	for _, c := range s.cars {
		c.Path = c.Path[:0]
		for _, wp := range c.route {
			c.Path = append(c.Path, wp.P)
		}
		if (c.State == AtGate && c.wait < 0.6) || (c.State == ToSpot && c.Pos.Sub(entry).Len() < 6) {
			gates.EntryOpen = true
		}
		if (c.State == Paying && c.wait < 0.6) || (c.State == Exiting && c.Pos.Sub(exit).Len() < 6) {
			gates.ExitOpen = true
		}
	}
	return Snapshot{
		T: s.clock, Cars: s.cars, Spots: s.lot.Spots, Stats: st,
		Config: s.cfg, Gates: gates, Queue: len(s.pending),
	}
}
