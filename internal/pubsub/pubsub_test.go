package pubsub

import "testing"

func TestPublishSubscribe(t *testing.T) {
	var h Hub[int]
	a, unsubA := h.Subscribe(1)
	b, unsubB := h.Subscribe(1)
	h.Publish(1)
	if <-a != 1 || <-b != 1 {
		t.Fatal("valore non ricevuto")
	}
	unsubB()
	h.Publish(2)
	h.Publish(3) // buffer di a pieno: perso, senza bloccare
	if v := <-a; v != 2 {
		t.Fatalf("atteso 2, ottenuto %d", v)
	}
	select {
	case v := <-b:
		t.Fatalf("b ha ricevuto %d dopo l'annullamento", v)
	default:
	}
	unsubA()
}
