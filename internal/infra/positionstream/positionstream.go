// Package positionstream distributes saved route points to live subscribers.
package positionstream

import (
	"sync"

	"github.com/google/uuid"

	"github.com/ArtemST2006/AvitoLab/internal/model"
)

// Hub keeps a buffer and a stop signal for each subscriber.
type Hub struct {
	mu    sync.Mutex
	trips map[uuid.UUID]map[chan model.Position]chan struct{}
}

// New creates an empty hub.
func New() *Hub {
	return &Hub{trips: make(map[uuid.UUID]map[chan model.Position]chan struct{})}
}

// Subscribe returns the updates, the stop signal, and the cleanup function.
func (h *Hub) Subscribe(tripID uuid.UUID) (points <-chan model.Position, done <-chan struct{}, unsubscribe func()) {
	const bufferSize = 16
	updates := make(chan model.Position, bufferSize)
	stopped := make(chan struct{})

	h.mu.Lock()
	if h.trips == nil {
		close(stopped)
	} else {
		if h.trips[tripID] == nil {
			h.trips[tripID] = make(map[chan model.Position]chan struct{})
		}
		h.trips[tripID][updates] = stopped
	}
	h.mu.Unlock()

	return updates, stopped, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.remove(tripID, updates)
	}
}

// Publish delivers a point to all subscribers that can accept it.
func (h *Hub) Publish(point model.Position) {
	h.mu.Lock()
	defer h.mu.Unlock()

	for updates := range h.trips[point.TripID] {
		select {
		case updates <- point:
		default:
			h.remove(point.TripID, updates)
		}
	}
}

// CloseTrip stops all subscribers of a completed trip.
func (h *Hub) CloseTrip(tripID uuid.UUID) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closeTrip(tripID)
}

// Close stops the hub during service shutdown.
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for tripID := range h.trips {
		h.closeTrip(tripID)
	}
	h.trips = nil
}

// remove is called with h.mu held.
func (h *Hub) remove(tripID uuid.UUID, updates chan model.Position) {
	subs := h.trips[tripID]
	if stopped, ok := subs[updates]; ok {
		close(stopped)
		delete(subs, updates)
		if len(subs) == 0 {
			delete(h.trips, tripID)
		}
	}
}

// closeTrip is called with h.mu held.
func (h *Hub) closeTrip(tripID uuid.UUID) {
	for _, stopped := range h.trips[tripID] {
		close(stopped)
	}
	delete(h.trips, tripID)
}
