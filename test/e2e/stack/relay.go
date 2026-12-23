package stack

import (
	"fmt"
	"io"
	"net"
	"slices"
	"sync"
	"time"
)

// relay is an address that stays the same while Portals come and go, like that of a Service.
// It passes each connection on to the first target that accepts it.
type relay struct {
	listener net.Listener

	mu      sync.Mutex
	targets []string
}

func startRelay(address string) (*relay, error) {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return nil, fmt.Errorf("is another run or Portal using the address? %w", err)
	}
	r := &relay{listener: listener}
	go r.serve()
	return r, nil
}

// add makes the relay use a target. Those that were added earlier are preferred.
func (r *relay) add(target string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !slices.Contains(r.targets, target) {
		r.targets = append(r.targets, target)
	}
}

func (r *relay) remove(target string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.targets = slices.DeleteFunc(r.targets, func(other string) bool { return other == target })
}

func (r *relay) serve() {
	for {
		connection, err := r.listener.Accept()
		if err != nil {
			return // It was closed.
		}
		go r.pass(connection)
	}
}

func (r *relay) pass(client net.Conn) {
	defer func() { _ = client.Close() }()
	r.mu.Lock()
	targets := slices.Clone(r.targets)
	r.mu.Unlock()
	for _, target := range targets {
		server, err := net.DialTimeout("tcp", target, time.Second)
		if err != nil {
			continue
		}
		done := make(chan struct{}, 2)
		transfer := func(to, from net.Conn) {
			_, _ = io.Copy(to, from) // Whoever is cut off notices it.
			done <- struct{}{}
		}
		go transfer(server, client)
		go transfer(client, server)
		<-done
		_ = server.Close()
		return
	}
}

func (r *relay) close() {
	_ = r.listener.Close()
}
