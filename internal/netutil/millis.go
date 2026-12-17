package netutil

import "time"

// Millis converte una durata in millisecondi, con i decimali fino al microsecondo.
func Millis(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
