package main

import "sync"

// Hub tells every open stream "something committed, build your delta now".
// A subscriber is one browser tab's SSE connection.
type Hub struct {
	mu   sync.Mutex
	subs map[*Sub]struct{}
}

type Sub struct {
	user  *User
	wakeC chan struct{}
	msgC  chan []byte // ready-made SSE messages for this User (automation toasts)
	done  chan struct{}
	once  sync.Once
}

func newHub() *Hub { return &Hub{subs: map[*Sub]struct{}{}} }

func (h *Hub) add(u *User) *Sub {
	s := &Sub{user: u, wakeC: make(chan struct{}, 1), msgC: make(chan []byte, 16), done: make(chan struct{})}
	h.mu.Lock()
	h.subs[s] = struct{}{}
	// at most 10 streams per User: close the oldest beyond that
	n := 0
	for o := range h.subs {
		if o.user.ID == u.ID {
			n++
		}
	}
	if n > 10 {
		for o := range h.subs {
			if o.user.ID == u.ID && o != s {
				o.close()
				delete(h.subs, o)
				break
			}
		}
	}
	h.mu.Unlock()
	return s
}

func (h *Hub) remove(s *Sub) {
	h.mu.Lock()
	delete(h.subs, s)
	h.mu.Unlock()
	s.close()
}

func (s *Sub) close() { s.once.Do(func() { close(s.done) }) }

// wake nudges all subscribers (non-blocking; a pending nudge already covers this one).
func (h *Hub) wake() {
	h.mu.Lock()
	for s := range h.subs {
		select {
		case s.wakeC <- struct{}{}:
		default:
		}
	}
	h.mu.Unlock()
}

// push sends one named SSE event to every open stream of a User (dropped if their stream is backed up).
func (h *Hub) push(uid, event string, data []byte) {
	msg := []byte("event: " + event + "\ndata: " + string(data) + "\n\n")
	h.mu.Lock()
	for s := range h.subs {
		if s.user.ID == uid {
			select {
			case s.msgC <- msg:
			default:
			}
		}
	}
	h.mu.Unlock()
}

// closeUser ends every stream a User has (Captain's Tools logout).
func (h *Hub) closeUser(id string) {
	h.mu.Lock()
	for s := range h.subs {
		if s.user.ID == id {
			s.close()
		}
	}
	h.mu.Unlock()
}

// closeAll ends every open stream (shutdown), so the server does not wait for them.
func (h *Hub) closeAll() {
	h.mu.Lock()
	for s := range h.subs {
		s.close()
	}
	h.mu.Unlock()
}

func (h *Hub) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}
