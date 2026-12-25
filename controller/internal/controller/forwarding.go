package controller

import (
	"fmt"
	"log"
	"net"
	"strings"

	"antrea.io/libOpenflow/openflow15"
	"antrea.io/libOpenflow/protocol"

	"github.com/rmfm12345/SDN_Network_Security/controller/internal/topology"
)

const (
	// Above table-miss (0), below LLDP (0xffff)
	forwardingPriority = 10

	// A forwarding flow is deleted after this many seconds without
	// traffic, so stale paths eventually disappear.
	forwardingIdleTimeout = 30

	// Tag carried by every forwaring flow, so they can all be deleted
	// at once without touching the LLDP and table-miss flows
	forwardingCookie = 0x1
)

// forwards handles a unicast packet the switches did not know what to do
// with: it install flows along the shortes path to the destination
// and deliver this first packet directly.
func (c *Controller) forward(sc *switchConn, eth *protocol.Ethernet, frame []byte) {
	dstMAC := eth.HWDst

	// Multicast/broadcast (e.g. the IPv6 33:33:... traffic) is not forwarded.
	if len(dstMAC) != 6 || dstMAC[0]&0x01 != 0 {
		return
	}

	dst, ok := c.hosts.FindByMAC(dstMAC.String())
	if !ok {
		log.Printf("FORWARD %s: destination host unknown, dropping", dstMAC)
		return
	}

	path, ok := c.links.ShortestPath(sc.dpid, dst.At.DPID)
	if !ok {
		log.Printf("FORWARD %s: no path from %016x to %016x", dstMAC, sc.dpid, dst.At.DPID)
		return
	}

	// One flow per switch on the path: "packets for dstMAC leave by port X".
	for _, l := range path {
		c.installForwardingFlow(l.Src.DPID, dstMAC, l.Src.Port)
	}
	c.installForwardingFlow(dst.At.DPID, dstMAC, dst.At.Port) // last hop: the host

	log.Printf("PATH to %s: %s", dstMAC, pathString(path, dst.At))

	// Deliver this packet straight to the host: the flows may not be
	// installed yet on every switch when it would get there.
	c.sendToPort(dst.At, frame)
}

// installForwardingFlow tells a switch to send packets for dstMAC out of outPort.
func (c *Controller) installForwardingFlow(dpid uint64, dstMAC net.HardwareAddr, outPort uint32) {
	sc, ok := c.conn(dpid)
	if !ok {
		return
	}

	flow := openflow15.NewFlowMod()
	flow.TableId = 0
	flow.Priority = forwardingPriority
	flow.IdleTimeout = forwardingIdleTimeout
	flow.Cookie = forwardingCookie

	flow.Match.AddField(*openflow15.NewEthDstField(dstMAC, nil))

	actions := openflow15.NewInstrApplyActions()
	if err := actions.AddAction(openflow15.NewActionOutput(outPort), false); err != nil {
		log.Printf("failed to build forwarding flow for dpid=%016x: %v", dpid, err)
		return
	}
	flow.AddInstruction(actions)

	sc.send(flow)
}

// pathString formats a path as "s1:3 -> s3:1".
func pathString(path []topology.Link, last topology.LinkEnd) string {
	hops := make([]string, 0, len(path)+1)
	for _, l := range path {
		hops = append(hops, fmt.Sprintf("s%d:%d", l.Src.DPID, l.Src.Port))
	}
	hops = append(hops, fmt.Sprintf("s%d:%d", last.DPID, last.Port))
	return strings.Join(hops, " -> ")
}

// clearForwardingFlows deletes the forwarding flows from every switch.
// it is called whe the topology changes: paths computed before the change
// may now use a link that is gone. The nest packet of each flow goes to the
// controller again and gets a new path
func (c *Controller) clearForwardingFlows(reason string) {
	log.Printf("CLEARING FORWARDING FLOWS (%s)", reason)

	for _, sc := range c.allConns() {
		del := openflow15.NewFlowMod()
		del.Command = openflow15.FC_DELETE
		del.TableId = openflow15.OFPTT_ALL

		// Only flows whose cookie is exactly forwardingCookie.
		del.Cookie = forwardingCookie
		del.CookieMask = 0xffffffffffffffff

		sc.send(del)
	}
}
