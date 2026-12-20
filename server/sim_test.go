package main

import (
	"math"
	"testing"
)

func TestAStarReachesEverySpotAndTheExit(t *testing.T) {
	l := NewLot()
	for _, sp := range l.Spots {
		in := l.G.AStar(l.Gate, sp.node)
		if len(in) == 0 || in[len(in)-1] != sp.node {
			t.Fatalf("no path from gate to spot %s", sp.ID)
		}
		if out := l.G.AStar(sp.node, l.ExitGate); len(out) == 0 {
			t.Fatalf("no path from spot %s to exit", sp.ID)
		}
	}
}

func TestOneWayGraphHasNoPathBackwards(t *testing.T) {
	l := NewLot()
	if p := l.G.AStar(l.ExitGate, l.Gate); p != nil {
		t.Fatalf("expected no path against traffic, got %v", p)
	}
}

func TestChargePowerTapersAfter80Percent(t *testing.T) {
	if ChargePower(0.5, 50) != 50 {
		t.Fatal("expected full power below 80%")
	}
	if p := ChargePower(0.9, 50); math.Abs(p-25) > 1e-9 {
		t.Fatalf("expected 25 kW at 90%%, got %v", p)
	}
	if p := ChargePower(1.0, 50); math.Abs(p-5) > 1e-9 {
		t.Fatalf("expected 10%% floor, got %v", p)
	}
}

func TestEVFullLifecycle(t *testing.T) {
	s := NewSim(1)
	s.cfg.SpawnPerMin = 0
	s.cfg.TimeScale = 600
	if err := s.Enqueue(true); err != nil {
		t.Fatal(err)
	}
	seen := map[CarState]bool{}
	for i := 0; i < 20000 && s.stats.Served == 0; i++ {
		s.Step(0.1)
		for _, c := range s.cars {
			seen[c.State] = true
		}
	}
	for _, st := range []CarState{Arriving, AtGate, ToSpot, Plugging, Charging, Unplugging, Leaving, Paying} {
		if !seen[st] {
			t.Errorf("never saw state %s", st)
		}
	}
	if s.stats.Served != 1 || s.stats.Revenue <= 0 || s.stats.EnergyKWh <= 0 {
		t.Fatalf("unexpected stats: %+v", s.stats)
	}
	for _, sp := range s.lot.Spots {
		if sp.Status != SpotFree {
			t.Fatalf("spot %s not released", sp.ID)
		}
	}
}

// Invariant under load: a spot is never assigned to two cars, and the
// simulation keeps serving cars (no deadlock).
func TestNoDoubleBookingAndNoDeadlock(t *testing.T) {
	s := NewSim(7)
	s.cfg.SpawnPerMin = 60
	s.cfg.TimeScale = 300
	for i := 0; i < 30000; i++ {
		s.Step(0.1)
		owner := map[string]int{}
		for _, c := range s.cars {
			if c.SpotID == "" {
				continue
			}
			if other, ok := owner[c.SpotID]; ok {
				t.Fatalf("spot %s held by cars %d and %d", c.SpotID, other, c.ID)
			}
			owner[c.SpotID] = c.ID
		}
	}
	if s.stats.Served < 100 {
		t.Fatalf("only %d cars served: possible deadlock", s.stats.Served)
	}
}
