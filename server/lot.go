package main

import (
	"container/heap"
	"fmt"
	"math"
)

// Vec2 is a point on the ground plane. Y (height) is only a rendering concern.
type Vec2 struct {
	X float64 `json:"x"`
	Z float64 `json:"z"`
}

func (a Vec2) Add(b Vec2) Vec2      { return Vec2{a.X + b.X, a.Z + b.Z} }
func (a Vec2) Sub(b Vec2) Vec2      { return Vec2{a.X - b.X, a.Z - b.Z} }
func (a Vec2) Scale(k float64) Vec2 { return Vec2{a.X * k, a.Z * k} }
func (a Vec2) Dot(b Vec2) float64   { return a.X*b.X + a.Z*b.Z }
func (a Vec2) Len() float64         { return math.Hypot(a.X, a.Z) }

// Graph is the road network. Edges are directed: traffic is one-way
// (entry -> aisles -> exit), which removes head-on conflicts in the aisles.
type Graph struct {
	Nodes []Vec2
	Adj   [][]int
}

func (g *Graph) add(p Vec2) int {
	g.Nodes = append(g.Nodes, p)
	g.Adj = append(g.Adj, nil)
	return len(g.Nodes) - 1
}

func (g *Graph) link(a, b int) { g.Adj[a] = append(g.Adj[a], b) }

func (g *Graph) dist(a, b int) float64 { return g.Nodes[a].Sub(g.Nodes[b]).Len() }

// --- A* ------------------------------------------------------------------

type pqItem struct {
	node int
	f    float64
}
type pq []pqItem

func (p pq) Len() int           { return len(p) }
func (p pq) Less(i, j int) bool { return p[i].f < p[j].f }
func (p pq) Swap(i, j int)      { p[i], p[j] = p[j], p[i] }
func (p *pq) Push(x any)        { *p = append(*p, x.(pqItem)) }
func (p *pq) Pop() any          { old := *p; it := old[len(old)-1]; *p = old[:len(old)-1]; return it }

// AStar returns the node ids from `from` to `to` (both included), or nil.
// Heuristic: straight-line distance, which never overestimates on a road
// network, so the path found is the shortest one.
func (g *Graph) AStar(from, to int) []int {
	gScore := map[int]float64{from: 0}
	came := map[int]int{}
	closed := map[int]bool{}
	open := &pq{{from, g.dist(from, to)}}

	for open.Len() > 0 {
		cur := heap.Pop(open).(pqItem).node
		if cur == to {
			path := []int{cur}
			for cur != from {
				cur = came[cur]
				path = append([]int{cur}, path...)
			}
			return path
		}
		if closed[cur] {
			continue
		}
		closed[cur] = true
		for _, nb := range g.Adj[cur] {
			tentative := gScore[cur] + g.dist(cur, nb)
			if old, ok := gScore[nb]; !ok || tentative < old {
				gScore[nb] = tentative
				came[nb] = cur
				heap.Push(open, pqItem{nb, tentative + g.dist(nb, to)})
			}
		}
	}
	return nil
}

func (g *Graph) PathLen(p []int) float64 {
	total := 0.0
	for i := 1; i < len(p); i++ {
		total += g.dist(p[i-1], p[i])
	}
	return total
}

// --- Parking lot layout ----------------------------------------------------

// Spot statuses and OCPP-style charger statuses.
const (
	SpotFree     = "free"
	SpotReserved = "reserved"
	SpotOccupied = "occupied"

	ChargerAvailable = "Available"
	ChargerPreparing = "Preparing"
	ChargerCharging  = "Charging"
	ChargerFinishing = "Finishing"
)

type Spot struct {
	ID      string  `json:"id"`
	Pos     Vec2    `json:"pos"`
	Heading float64 `json:"heading"` // direction a parked car faces (radians, three.js rotation.y)
	EV      bool    `json:"ev"`
	Status  string  `json:"status"`
	CarID   int     `json:"carId,omitempty"`
	Charger string  `json:"charger,omitempty"`

	node int     // aisle node in front of the spot
	cost float64 // driving distance from the entry gate
}

type Lot struct {
	G                           Graph
	Spots                       []*Spot
	Entry, Gate, ExitGate, Exit int
}

// NewLot builds 4 rows x 12 spots around two one-way aisles:
//
//	entry -> gate -> west spine -> aisle (z=-8 or z=+8, west to east) -> east spine -> exit gate -> exit
//
// Row D (outer row of the z=+8 aisle) has 6 EV charging spots.
func NewLot() *Lot {
	l := &Lot{}
	g := &l.G

	l.Entry = g.add(Vec2{-44, 0})
	l.Gate = g.add(Vec2{-26, 0})
	west := g.add(Vec2{-20, 0})
	g.link(l.Entry, l.Gate)
	g.link(l.Gate, west)

	east := g.add(Vec2{20, 0})
	l.ExitGate = g.add(Vec2{26, 0})
	l.Exit = g.add(Vec2{46, 0})
	g.link(east, l.ExitGate)
	g.link(l.ExitGate, l.Exit)

	for ai, az := range []float64{-8, 8} {
		prev := g.add(Vec2{-20, az})
		g.link(west, prev)
		for i := 0; i < 12; i++ {
			n := g.add(Vec2{-16.5 + float64(i)*3, az})
			g.link(prev, n)
			prev = n
			for side, dz := range []float64{-4.5, 4.5} {
				heading := 0.0 // facing +z
				if dz < 0 {
					heading = math.Pi
				}
				row := rune('A' + ai*2 + side)
				l.Spots = append(l.Spots, &Spot{
					ID:      fmt.Sprintf("%c%02d", row, i+1),
					Pos:     Vec2{g.Nodes[n].X, az + dz},
					Heading: heading,
					EV:      row == 'D' && i < 6,
					Status:  SpotFree,
					node:    n,
				})
			}
		}
		end := g.add(Vec2{20, az})
		g.link(prev, end)
		g.link(end, east)
	}

	for _, s := range l.Spots {
		s.cost = g.PathLen(g.AStar(l.Gate, s.node)) + 4.5
		if s.EV {
			s.Charger = ChargerAvailable
		}
	}
	return l
}

func (l *Lot) pos(n int) Vec2 { return l.G.Nodes[n] }
