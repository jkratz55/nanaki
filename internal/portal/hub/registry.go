package hub

import "sync"

// registry knows the sessions of this replica. There can be several for a cluster for a
// moment, until the older ones have noticed that they were superseded.
type registry struct {
	mu       sync.Mutex
	sessions map[*session]struct{}
}

func newRegistry() *registry {
	return &registry{sessions: make(map[*session]struct{})}
}

func (r *registry) add(s *session) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sessions[s] = struct{}{}
}

func (r *registry) remove(s *session) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.sessions, s)
}

// recheck makes the sessions of a cluster find out whether they may go on. An empty ID
// means all clusters. It never waits.
func (r *registry) recheck(clusterID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for s := range r.sessions {
		if clusterID == "" || clusterID == s.agent.clusterID {
			s.requestCheck()
		}
	}
}

// requestClaim makes the sessions of a cluster look for operations. An empty ID means all
// clusters. It never waits.
func (r *registry) requestClaim(clusterID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for s := range r.sessions {
		if clusterID == "" || clusterID == s.agent.clusterID {
			s.requestClaim()
		}
	}
}
