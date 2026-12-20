package controller

import (
	"log"
	"net"

	"antrea.io/libOpenflow/protocol"

	"github.com/rmfm12345/SDN_Network_Security/controller/internal/topology"
)

// learnHost records the sender of a packet as a host connected to the
// port the packet came in on, unless the packet did not come from a host
func (c *Controller) learnHost(sc *switchConn, inPort uint32, eth *protocol.Ethernet) {
	mac := eth.HWSrc

	// Multicast/broadcast addresses are never a sender
	if len(mac) != 6 || mac[0]&0x01 != 0 {
		return
	}

	at := topology.LinkEnd{DPID: sc.dpid, Port: inPort}

	// Packets arriving on a link between switches were sent by
	// something further away, not by a host on this port
	if c.links.IsLinkPort(at) {
		return
	}

	// Switch interfaces also send traffic
	// they are not host
	if c.registry.IsSwitchMAC(mac.String()) {
		return
	}

	old, existed, now := c.hosts.Learn(mac.String(), at, senderIP(eth))

	switch {
	case !existed:
		log.Printf("HOST DISCOVERED: mac=%s ip=%s at %016x:%d", now.MAC, ipString(now.IP), at.DPID, at.Port)

	case old.At != now.At:
		log.Printf(
			"HOST MOVED: mac=%s from %016x:%d to %016x:%d",
			now.MAC, old.At.DPID, old.At.Port, at.DPID, at.Port,
		)
		c.clearForwardingFlows("host moved")

	case !old.IP.Equal(now.IP):
		log.Printf("HOST IP LEARNED: mac=%s ip=%s at %016x:%d", now.MAC, ipString(now.IP), at.DPID, at.Port)
	}
}

// senderIP returns the sender's IPv4 address from an ARP or IPv4 packet.
func senderIP(eth *protocol.Ethernet) net.IP {
	switch p := eth.Data.(type) {
	case *protocol.ARP:
		return p.IPSrc
	case *protocol.IPv4:
		return p.NWSrc
	}
	return nil
}

// removeHosts logs and forgets hosts that are no longer reachable.
func (c *Controller) removeHosts(hosts []topology.Host, reason string) {
	for _, h := range hosts {
		log.Printf("HOST REMOVED: mac=%s at %016x:%d (%s)", h.MAC, h.At.DPID, h.At.Port, reason)
	}
	if len(hosts) > 0 {
		c.clearForwardingFlows("host removed")
	}
}

func ipString(ip net.IP) string {
	if ip == nil {
		return "?"
	}
	return ip.String()
}
