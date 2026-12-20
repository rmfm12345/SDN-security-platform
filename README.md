# SDN Network Security

An SDN controller written from scratch in **Go**, focused on network security, and tested on an emulated network built with **Mininet** and **Open vSwitch** over **OpenFlow 1.5**.

The controller **learns the network topology on its own** (switches, ports, links between switches and hosts), keeps it up to date when something changes, and uses it to forward traffic along loop-free shortest paths.

OpenFlow message encoding/decoding is handled by [`antrea.io/libOpenflow`](https://github.com/antrea-io/libOpenflow) (`openflow15` package). The TCP server, per-switch connection handling, message dispatch, topology discovery and forwarding logic are implemented in this project.

## Architecture

**Control plane:** every switch connects to the controller at `tcp:127.0.0.1:6653` (OpenFlow 1.5).

**Data plane:**
```
           ┌────────────────────────┐
           │                        │
  h1 ──── s1 ──────── s2 ──────── s3 ──── h3
                      │
                      h2
```

- 3 hosts (`h1`, `h2`, `h3`), each connected to one switch.
- 3 OVS switches connected in a triangle (`s1–s2`, `s2–s3`, `s1–s3`), which creates a loop in the topology.
- The switches run in `fail-mode secure`: they only forward traffic according to the flows installed by the controller.

### Controller design

```
Start()  ── net.Listen(":6653") ── Accept() loop
              │
              ├── go expireLinks()               removes links not seen for 15 s
              │
              ├── go handleConnection(conn)      one goroutine per switch
              │      ├── util.MessageStream       (libOpenflow: decode/encode)
              │      ├── sends HELLO
              │      └── for/select:
              │            Inbound     → dispatch(msg) → handleHello / handleFeaturesReply /
              │                                           handleMultipartReply / handlePortStatus /
              │                                           handlePacketIn / handleEchoRequest /
              │                                           handleError
              │            LLDP ticker → sendLLDP()      (every 5 s)
              │            Error       → "SWITCH DISCONNECTED", switch removed, goroutine exits
              │
              └── go handleConnection(conn)      ...
```

- Messages from a given switch are handled **in order, by a single goroutine**. Per-switch state (such as the DPID) lives in a `switchConn` value owned by that goroutine.
- The topology is kept in three registries shared by all switches, each protected by a `sync.RWMutex`: `SwitchRegistry` (switches and ports), `LinkRegistry` (links between switches) and `HostRegistry` (hosts).
- Live connections are also kept in a map by DPID, so the goroutine of one switch can send messages to another switch (needed for ARP delivery and for installing flows along a path). Sends to another switch give up if that connection closes, instead of blocking forever.

### OpenFlow flows installed on each switch

| Priority | Match | Action | Purpose |
|---|---|---|---|
| `65535` | `eth_type=0x88cc` | output `CONTROLLER` | LLDP always reaches the controller |
| `10` | `eth_dst=<host MAC>` | output `<port>` | Forwarding, installed on demand, expires after 30 s idle |
| `0` | *(anything)* | output `CONTROLLER` | Table-miss: unknown traffic goes to the controller |

### Link discovery (LLDP)

The controller learns how the switches are connected using LLDP (the same technique as OFDP, used by Ryu and ONOS):

1. When a switch connects, the controller installs the LLDP flow above.
2. For every live port, the controller sends a `PACKET_OUT` containing an LLDP frame that says "I left switch *X*, port *Y*". This happens right after the port list arrives and then every 5 seconds.
3. The switch on the other end of the cable receives the frame and sends it back to the controller in a `PACKET_IN`, together with the port it came in on.
4. Sender (from the frame) + receiver (from the `PACKET_IN`) = one link, stored in the `LinkRegistry`.

Each physical cable shows up as two unidirectional links (one per direction). Ports connected to hosts produce no links, because hosts do not send LLDP back. An LLDP frame only crosses one cable and is never forwarded further, so discovery works the same on any topology, loops included.

LLDP frames are built and parsed by our own `internal/lldp` package. The one in libOpenflow (`protocol/lldp.go`) is broken: it writes the wrong TLVs and has no End TLV.

### Reacting to topology changes

| Event | How it is detected | What the controller does |
|---|---|---|
| Port goes down / is deleted | `PORT_STATUS` from the switch | Removes the links and hosts of that port immediately |
| Port comes back up | `PORT_STATUS` from the switch | Sends LLDP right away to rediscover its links |
| Link stops working without a `PORT_STATUS` | No LLDP received for 15 s | Link expires |
| Switch disconnects | TCP connection closes | Removes the switch, its links and its hosts |

If a switch reconnects before its old connection is cleaned up, the old connection does not delete the new one: each connection only removes the registry entry if it is still the one it created.

### Host discovery

Every `PACKET_IN` carries the source MAC and the port the packet came in on. The sender is learned as a host on that port, unless:

- the source MAC is multicast/broadcast;
- the port is a link between switches (the packet came from further away);
- the MAC belongs to a switch port (Linux sends IPv6 traffic from the switch interfaces).

The host's IPv4 address is learned from ARP and IPv4 packets. Hosts are usually discovered as soon as Mininet starts, from the IPv6 traffic they send on their own.

### ARP without flooding

Flooding ARP in a topology with a loop would cause a broadcast storm, so the switches never flood. Instead, the controller delivers ARP itself:

- **Request** ("who has 10.0.0.2?"): sent straight to the host that owns that IP.
- **Reply**: sent straight to the host that asked.
- **Unknown destination**: sent to every host port, but never over a link between switches, so it cannot loop. The reply teaches the controller the missing IP.

### Forwarding

When a unicast packet for a known host reaches the controller:

1. The controller looks up where the destination host is (`HostRegistry`).
2. It computes the shortest path between switches with a **breadth-first search** over the `LinkRegistry`.
3. It installs a flow `eth_dst=<host MAC> → output <port>` on every switch of the path.
4. It delivers this first packet directly to the host. The following packets are forwarded by the switches without involving the controller.

BFS returns a single path with the fewest hops, so traffic never goes around the loop.

## Project structure

```
.
├── controller/                     # SDN controller (Go)
│   ├── cmd/controller/main.go      # Entry point
│   └── internal/
│       ├── controller/
│       │   ├── controller.go       # TCP server, connection loop, dispatch, handshake, PACKET_IN
│       │   ├── conns.go            # Connections by DPID, safe sending, PACKET_OUT helper
│       │   ├── discovery.go        # LLDP flow, periodic LLDP sending, link learning and expiry
│       │   ├── portstatus.go       # PORT_STATUS handling, removal of links/switches
│       │   ├── hosts.go            # Host learning from PACKET_IN
│       │   ├── arp.go              # ARP delivery without flooding
│       │   ├── forwarding.go       # Shortest-path forwarding and flow installation
│       │   └── errors.go           # Readable logging of OpenFlow ERROR messages
│       ├── lldp/                   # Builds and parses LLDP frames
│       └── topology/
│           ├── switch.go           # Switch and Port types
│           ├── registry.go         # Switch and port registry
│           ├── topology.go         # Link registry
│           ├── host.go             # Host registry
│           ├── path.go             # Shortest path between switches (BFS)
│           └── *_test.go           # Unit tests
└── topology/
    └── topology.py                 # Mininet topology
```

## Current status

Implemented:
- [x] OpenFlow 1.5 handshake (`HELLO`, `FEATURES_REQUEST` / `FEATURES_REPLY`)
- [x] Keepalive (`ECHO_REQUEST` / `ECHO_REPLY`)
- [x] Readable logging of `ERROR` messages (error type, code and the request that failed)
- [x] Port discovery (`MULTIPART_REQUEST` of type `PORT_DESC`)
- [x] Link discovery between switches (LLDP)
- [x] Link expiry, `PORT_STATUS` handling and switch removal on disconnect
- [x] Host discovery (MAC, IPv4 and switch port)
- [x] ARP delivery without flooding
- [x] Shortest-path forwarding (BFS): `pingall` succeeds on a topology with a loop
- [x] One goroutine per switch; runs clean under the Go race detector

Next steps:
- [ ] Delete forwarding flows when the topology changes, so traffic is rerouted immediately
- [ ] Test on larger topologies (tree, torus)
- [ ] Security features (firewall/ACLs, ARP spoofing detection, attack detection, ...)

## Installation (Fedora)

### Base tools
```bash
sudo dnf install -y \
    git \
    python3 \
    iproute \
    iputils \
    net-tools
```

`net-tools` is required because Mininet uses `ifconfig` internally.

Optional, for inspecting OpenFlow traffic:
```bash
sudo dnf install -y tcpdump wireshark
```

### Open vSwitch
```bash
sudo dnf install -y openvswitch
sudo systemctl enable --now openvswitch
```

### Mininet
```bash
sudo dnf install -y mininet
```
> Use the Fedora package rather than `pip install mininet`. The pip package does not ship the `mnexec` binary, which Mininet needs to run.

### Go
```bash
sudo dnf install -y golang
```

### Go dependencies
Dependencies (including `antrea.io/libOpenflow`) are listed in `go.mod`. To download them:
```bash
cd controller
go mod download
```

## Running

You need two terminals, both starting from the project root. Start the controller first.

**Terminal 1: controller**
```bash
cd controller && go run ./cmd/controller
```

**Terminal 2: Mininet topology**
```bash
sudo python3 topology/topology.py
```

### Verifying

**Connection.** At the Mininet prompt:
```
mininet> sh ovs-vsctl show
```
Each bridge (`s1`, `s2`, `s3`) should show `is_connected: true`. For each switch, the controller logs `HELLO received ... version=6` (OpenFlow 1.5), then `SWITCH CONNECTED` followed by its list of ports.

**Links.** A moment later the controller logs one `LINK DISCOVERED` line per link direction. In this topology that is 6 lines:
```
LINK DISCOVERED: 0000000000000001:2 -> 0000000000000002:2
LINK DISCOVERED: 0000000000000002:2 -> 0000000000000001:2
LINK DISCOVERED: 0000000000000001:3 -> 0000000000000003:3
LINK DISCOVERED: 0000000000000003:3 -> 0000000000000001:3
LINK DISCOVERED: 0000000000000002:3 -> 0000000000000003:2
LINK DISCOVERED: 0000000000000003:2 -> 0000000000000002:3
```
You can compare them with the cabling reported by `mininet> net`.

**Hosts.** A few seconds later:
```
HOST DISCOVERED: mac=00:00:00:00:00:01 ip=? at 0000000000000001:1
HOST DISCOVERED: mac=00:00:00:00:00:02 ip=? at 0000000000000002:1
HOST DISCOVERED: mac=00:00:00:00:00:03 ip=? at 0000000000000003:1
```

**Forwarding.**
```
mininet> pingall
*** Results: 0% dropped (6/6 received)
```
The controller logs the learned IPs (`HOST IP LEARNED`), the ARP deliveries and one `PATH` line per installed path, e.g. `PATH to 00:00:00:00:00:03: s1:3 -> s3:1`. To see the flows on a switch:
```
mininet> sh ovs-ofctl -O OpenFlow15 dump-flows s1
```

**Topology changes.**
```
mininet> link s1 s2 down      # PORT down + 2x LINK REMOVED, immediately
mininet> link s1 s2 up        # PORT live + 2x LINK DISCOVERED, immediately
mininet> sh ovs-vsctl del-controller s2                       # SWITCH REMOVED + its links and host
mininet> sh ovs-vsctl set-controller s2 tcp:127.0.0.1:6653    # s2 comes back
```

### Tests

Unit tests run without Mininet:
```bash
cd controller && go test ./...
```

To check for data races during development, run the controller with the race detector:
```bash
cd controller && go run -race ./cmd/controller
```

### Cleaning up

If Mininet exits unexpectedly:
```bash
sudo mn -c
```
