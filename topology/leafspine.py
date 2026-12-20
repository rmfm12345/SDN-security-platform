#!/usr/bin/env python3
"""Leaf-spine (data center) topology for testing the controller.

    spine:   s1  s2  s3  s4             every leaf is wired to every spine
    leaf:    s5 ... s12
    hosts:   2 per leaf (h1 ... h16)

12 switches, 16 hosts, 32 cables between switches.
"""

from mininet.topo import Topo
from mininet.net import Mininet
from mininet.cli import CLI
from mininet.log import setLogLevel
from mininet.node import OVSSwitch

NUM_SPINES = 4
NUM_LEAVES = 8
HOSTS_PER_LEAF = 2


class LeafSpineTopology(Topo):
    def build(self):
        spines = [self.addSwitch("s%d" % (i + 1)) for i in range(NUM_SPINES)]

        host_number = 1
        for i in range(NUM_LEAVES):
            leaf = self.addSwitch("s%d" % (NUM_SPINES + i + 1))

            # Hosts first, so they get the leaf's lowest port numbers (1, 2).
            for _ in range(HOSTS_PER_LEAF):
                host = self.addHost("h%d" % host_number)
                self.addLink(host, leaf)
                host_number += 1

            # Then one cable from this leaf to every spine.
            for spine in spines:
                self.addLink(leaf, spine)


def configure_switch(switch):
    switch.cmd("ovs-vsctl set bridge %s protocols=OpenFlow15" % switch.name)
    switch.cmd("ovs-vsctl set-fail-mode %s secure" % switch.name)
    switch.cmd("ovs-vsctl set-controller %s tcp:127.0.0.1:6653" % switch.name)


def main():
    net = Mininet(
        topo=LeafSpineTopology(),
        switch=OVSSwitch,
        controller=None,
        autoSetMacs=True,
    )

    net.start()

    for switch in net.switches:
        configure_switch(switch)

    CLI(net)
    net.stop()


if __name__ == "__main__":
    setLogLevel("info")
    main()