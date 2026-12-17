// Package pubsub distribuisce valori a più abbonati (es. gli stream SSE)
// senza mai bloccare chi pubblica.
package pubsub

import "sync"

// Hub è un elenco di abbonati. Il valore zero è pronto all'uso.
type Hub[T any] struct {
	mu   sync.Mutex
	subs map[chan T]struct{}
}

// Subscribe restituisce un canale con buffer della dimensione indicata e la
// funzione che annulla l'abbonamento.
func (h *Hub[T]) Subscribe(buffer int) (<-chan T, func()) {
	ch := make(chan T, buffer)
	h.mu.Lock()
	if h.subs == nil {
		h.subs = map[chan T]struct{}{}
	}
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.subs, ch)
		h.mu.Unlock()
	}
}

// Publish invia v a tutti gli abbonati. Un abbonato con il buffer pieno perde
// questo valore e riceverà il successivo.
func (h *Hub[T]) Publish(v T) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- v:
		default:
		}
	}
}
