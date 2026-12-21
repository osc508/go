package osc508

import (
	"sync"
	"time"
)

// answerTimeout is how long a terminal that answers neither the query nor the
// fence is waited for.
const answerTimeout = time.Second

// Auto uses the terminal itself where it supports the protocol, and a socket
// where it doesn't, or where a multiplexer in between drops the sequences.
type Auto struct {
	inBand *InBand
	socket Transport

	mu     sync.Mutex
	chosen Transport
	closed bool
}

// NewAuto makes a transport that prefers inBand to socket (§10).
func NewAuto(inBand *InBand, socket Transport) *Auto {
	return &Auto{inBand: inBand, socket: socket}
}

func (a *Auto) Start(events func(Event)) {
	// The first event means the terminal has said yes, and the client sends
	// in answer to it, so the choice is made before it's passed on.
	a.inBand.Start(func(e Event) {
		a.choose(a.inBand)
		events(e)
	})
	go func() {
		select {
		case <-a.inBand.Decided():
		case <-time.After(answerTimeout):
		}
		if a.inBand.giveUp() && a.choose(a.socket) {
			a.socket.Start(events)
		}
	}()
}

func (a *Auto) choose(t Transport) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return false
	}
	a.chosen = t
	return true
}

func (a *Auto) Send(m Message) error {
	a.mu.Lock()
	chosen := a.chosen
	a.mu.Unlock()
	if chosen == nil {
		return ErrNotConnected
	}
	return chosen.Send(m)
}

// Drain waits for the terminal's last messages, if the terminal was asked
// anything in-band (§6.6). See [InBand.Drain].
func (a *Auto) Drain(timeout time.Duration) {
	a.inBand.Drain(timeout)
}

func (a *Auto) Close() error {
	a.mu.Lock()
	a.closed = true
	a.mu.Unlock()
	_ = a.inBand.Close()
	return a.socket.Close()
}
