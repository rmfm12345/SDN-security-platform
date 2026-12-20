package topology

import (
	"net"
	"sync"
	"time"
)

// Host is an end device seen on the network
type Host struct {
	MAC      string
	IP       net.IP  // last IPv4 address seen, nil if unknown
	At       LinkEnd // switch port the host is connected to
	LastSeen time.Time
}

// HostRegistry stores the hosts discovered from PACKET_IN messages.
type HostRegistry struct {
	mu    sync.RWMutex
	hosts map[string]Host // keyed by MAC
}

func NewHostRegistry() *HostRegistry {
	return &HostRegistry{
		hosts: make(map[string]Host),
	}
}

// Learn records that mac was just seen at the given port. ip may be nil
// when the packet carried no IPv4 addres; the previous one is kept.
// It returns the host as it was before and as it is now
func (r *HostRegistry) Learn(mac string, at LinkEnd, ip net.IP) (old Host, existed bool, now Host) {
	r.mu.Lock()
	defer r.mu.Unlock()

	old, existed = r.hosts[mac]

	now = Host{MAC: mac, IP: old.IP, At: at, LastSeen: time.Now()}
	if ip != nil {
		now.IP = ip
	}
	r.hosts[mac] = now

	return old, existed, now
}

// RemovePort removes the hosts connected to the given port.
func (r *HostRegistry) RemovePort(end LinkEnd) []Host {
	return r.removeIf(func(h Host) bool {
		return h.At == end
	})
}

// RemoveSwitch removes the hosts connected to the given switch.
func (r *HostRegistry) RemoveSwitch(dpid uint64) []Host {
	return r.removeIf(func(h Host) bool {
		return h.At.DPID == dpid
	})
}

func (r *HostRegistry) removeIf(match func(Host) bool) []Host {
	r.mu.Lock()
	defer r.mu.Unlock()

	var removed []Host
	for mac, h := range r.hosts {
		if match(h) {
			removed = append(removed, h)
			delete(r.hosts, mac)
		}
	}
	return removed
}

// Hosts returns a copy of all known hosts.
func (r *HostRegistry) Hosts() []Host {
	r.mu.RLock()
	defer r.mu.RUnlock()

	hosts := make([]Host, 0, len(r.hosts))
	for _, h := range r.hosts {
		hosts = append(hosts, h)
	}
	return hosts
}

// FindByIP returns the host that own the given IPv4 address.
func (r *HostRegistry) FindByIP(ip net.IP) (Host, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	for _, h := range r.hosts {
		if h.IP != nil && h.IP.Equal(ip) {
			return h, true
		}
	}
	return Host{}, false
}

// FindByMAC returns the host with the given MAC address.
func (r *HostRegistry) FindByMAC(mac string) (Host, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	h, ok := r.hosts[mac]
	return h, ok
}
