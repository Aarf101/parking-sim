package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/gorilla/websocket"
)

// ---- Engine: one goroutine owns the Sim -------------------------------------
//
// HTTP handlers never touch the Sim directly. They send a closure over a
// channel and wait for it to run inside the engine goroutine. No mutex on the
// world state, no data races.

type Engine struct {
	cmds chan func(*Sim)
	hub  *Hub
	seed int64
}

func (e *Engine) Do(fn func(*Sim)) {
	done := make(chan struct{})
	e.cmds <- func(s *Sim) { fn(s); close(done) }
	<-done
}

func (e *Engine) Run(ctx context.Context, tick time.Duration) {
	sim := NewSim(e.seed)
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	last := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case fn := <-e.cmds:
			if fn == nil { // reset
				sim = NewSim(time.Now().UnixNano())
				continue
			}
			fn(sim)
		case now := <-ticker.C:
			dt := min(now.Sub(last).Seconds(), 0.25)
			last = now
			sim.Step(dt)
			b, err := json.Marshal(sim.Snapshot())
			if err != nil {
				log.Printf("marshal: %v", err)
				continue
			}
			e.hub.Broadcast(b)
		}
	}
}

// ---- WebSocket hub ----------------------------------------------------------

type client struct {
	conn *websocket.Conn
	send chan []byte
}

type Hub struct {
	mu      sync.Mutex
	clients map[*client]struct{}
	last    []byte
}

func NewHub() *Hub { return &Hub{clients: map[*client]struct{}{}} }

// Broadcast never blocks the engine: a slow client just misses frames
// (the next snapshot supersedes it anyway).
func (h *Hub) Broadcast(b []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.last = b
	for c := range h.clients {
		select {
		case c.send <- b:
		default:
		}
	}
}

var upgrader = websocket.Upgrader{
	// Dev only: accept any origin. In production, check r.Header["Origin"].
	CheckOrigin: func(r *http.Request) bool { return true },
}

func (h *Hub) ServeWS(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	c := &client{conn: conn, send: make(chan []byte, 4)}
	h.mu.Lock()
	h.clients[c] = struct{}{}
	if h.last != nil {
		c.send <- h.last // new client gets the current world at once
	}
	h.mu.Unlock()

	go func() { // writer
		for b := range c.send {
			conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteMessage(websocket.TextMessage, b); err != nil {
				conn.Close()
				return
			}
		}
	}()
	for { // reader: only used to detect disconnects
		if _, _, err := conn.ReadMessage(); err != nil {
			break
		}
	}
	h.mu.Lock()
	delete(h.clients, c)
	close(c.send)
	h.mu.Unlock()
	conn.Close()
}

// ---- REST API ---------------------------------------------------------------

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func errJSON(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

type configPatch struct {
	SpawnPerMin *float64 `json:"spawnPerMin"`
	EVShare     *float64 `json:"evShare"`
	TimeScale   *float64 `json:"timeScale"`
	Speed       *float64 `json:"speed"`
	Paused      *bool    `json:"paused"`
}

func (p configPatch) validate() error {
	check := func(v *float64, lo, hi float64, name string) error {
		if v != nil && (*v < lo || *v > hi) {
			return errors.New(name + " out of range")
		}
		return nil
	}
	return errors.Join(
		check(p.SpawnPerMin, 0, 120, "spawnPerMin"),
		check(p.EVShare, 0, 1, "evShare"),
		check(p.TimeScale, 1, 600, "timeScale"),
		check(p.Speed, 0.1, 8, "speed"),
	)
}

func routes(eng *Engine, static string) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, r *http.Request) {
		var snap []byte
		eng.Do(func(s *Sim) { snap, _ = json.Marshal(s.Snapshot()) })
		w.Header().Set("Content-Type", "application/json")
		w.Write(snap)
	})

	mux.HandleFunc("GET /api/spots", func(w http.ResponseWriter, r *http.Request) {
		status := r.URL.Query().Get("status")
		out := []Spot{}
		eng.Do(func(s *Sim) {
			for _, sp := range s.lot.Spots {
				if status == "" || sp.Status == status {
					out = append(out, *sp) // copy: safe to use after Do returns
				}
			}
		})
		writeJSON(w, http.StatusOK, out)
	})

	// Asynchronous: the car joins the entry queue, so 202 Accepted, not 201.
	mux.HandleFunc("POST /api/vehicles", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			EV bool `json:"ev"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			errJSON(w, http.StatusBadRequest, "invalid JSON")
			return
		}
		var err error
		var queued int
		eng.Do(func(s *Sim) { err = s.Enqueue(body.EV); queued = len(s.pending) })
		if err != nil {
			errJSON(w, http.StatusConflict, err.Error())
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]int{"queued": queued})
	})

	mux.HandleFunc("PATCH /api/config", func(w http.ResponseWriter, r *http.Request) {
		var p configPatch
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			errJSON(w, http.StatusBadRequest, "invalid JSON")
			return
		}
		if err := p.validate(); err != nil {
			errJSON(w, http.StatusBadRequest, err.Error())
			return
		}
		var cfg Config
		eng.Do(func(s *Sim) {
			if p.SpawnPerMin != nil {
				s.cfg.SpawnPerMin = *p.SpawnPerMin
			}
			if p.EVShare != nil {
				s.cfg.EVShare = *p.EVShare
			}
			if p.TimeScale != nil {
				s.cfg.TimeScale = *p.TimeScale
			}
			if p.Speed != nil {
				s.cfg.Speed = *p.Speed
			}
			if p.Paused != nil {
				s.cfg.Paused = *p.Paused
			}
			cfg = s.cfg
		})
		writeJSON(w, http.StatusOK, cfg)
	})

	mux.HandleFunc("POST /api/reset", func(w http.ResponseWriter, r *http.Request) {
		eng.cmds <- nil
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("GET /ws", eng.hub.ServeWS)

	if st, err := os.Stat(static); err == nil && st.IsDir() {
		mux.Handle("/", http.FileServer(http.Dir(static)))
	}

	return logRequests(mux)
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ws" && r.URL.Path != "/api/state" {
			log.Printf("%s %s", r.Method, r.URL.Path)
		}
		next.ServeHTTP(w, r)
	})
}

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	static := flag.String("static", "../web/dist", "built frontend to serve (optional)")
	seed := flag.Int64("seed", 42, "random seed (same seed = same scenario)")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	eng := &Engine{cmds: make(chan func(*Sim)), hub: NewHub(), seed: *seed}
	go eng.Run(ctx, 100*time.Millisecond) // 10 Hz simulation tick

	srv := &http.Server{Addr: *addr, Handler: routes(eng, *static)}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		srv.Shutdown(shutdown)
	}()

	log.Printf("parking sim listening on %s", *addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
