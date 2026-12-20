package controller

import (
	"log"

	"antrea.io/libOpenflow/protocol"

	"github.com/rmfm12345/SDN_Network_Security/controller/internal/topology"
)

// handleARP delivers an ARP packet without letting the switches flood it
// which would loop forever in a topology with cycles.

// the controller knows where the destination host is, so the packet goes
// straight to it. Otherwise is is sent to every host port in the network
// but never over a link between switches.
func (c *Controller) handleARP(sc *switchConn, inPort uint32, arp *protocol.ARP, frame []byte) {
	from := topology.LinkEnd{DPID: sc.dpid, Port: inPort}

	if c.links.IsLinkPort(from) {
		return
	}

	var dst topology.Host
	var known bool

	switch arp.Operation {
	case protocol.Type_Request:
		dst, known = c.hosts.FindByIP(arp.IPDst)
	case protocol.Type_Reply:
		dst, known = c.hosts.FindByMAC(arp.HWDst.String())
	default:
		return
	}

	if known {
		log.Printf(
			"ARP %s -> %s: delivered to %016x:%d",
			arp.IPSrc, arp.IPDst, dst.At.DPID, dst.At.Port,
		)
		c.sendToPort(dst.At, frame)
		return
	}

	log.Printf("ARP %s -> %s: destination unknown, sending to all host ports", arp.IPSrc, arp.IPDst)
	c.sendToHostPorts(from, frame)
}

// sendToPort sends a frame out of the given swithc port
func (c *Controller) sendToPort(at topology.LinkEnd, frame []byte) {
	sc, ok := c.conn(at.DPID)
	if !ok {
		return
	}
	c.packetOut(sc, at.Port, frame)
}

// sendToHostPorts sends a frame out of every live port that is not a
// link between switches, except the port it came from.
func (c *Controller) sendToHostPorts(except topology.LinkEnd, frame []byte) {
	for _, sc := range c.allConns() {
		for _, port := range c.registry.Ports(sc.dpid) {
			end := topology.LinkEnd{DPID: sc.dpid, Port: port.Number}

			if port.State != "live" || end == except || c.links.IsLinkPort(end) {
				continue
			}
			c.packetOut(sc, port.Number, frame)
		}
	}
}
