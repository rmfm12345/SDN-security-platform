package topology

import "slices"

// ShortestPath returns the links to follow, in order, to go from switch
// src to switch dst using the fewest hops (breadth-first search).
// The path is empty when src == dst. ok is false when dst is unreachable.
func (r *LinkRegistry) ShortestPath(src, dst uint64) (path []Link, ok bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if src == dst {
		return nil, true
	}

	// The links leaving each switch.
	out := make(map[uint64][]Link)
	for _, l := range r.links {
		out[l.Src.DPID] = append(out[l.Src.DPID], l)
	}

	// via[x] is the link we used to reach switch x for the first time.
	via := make(map[uint64]Link)
	visited := map[uint64]bool{src: true}
	queue := []uint64{src}

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]

		for _, l := range out[cur] {
			next := l.Dst.DPID
			if visited[next] {
				continue
			}
			visited[next] = true
			via[next] = l

			if next == dst {
				// Walk back from dst to src, then reverse.
				for at := dst; at != src; at = via[at].Src.DPID {
					path = append(path, via[at])
				}
				slices.Reverse(path)
				return path, true
			}
			queue = append(queue, next)
		}
	}
	return nil, false
}
