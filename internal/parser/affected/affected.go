package affected

func Propagate(seeds map[string]bool, rev map[string][]string) map[string]bool {
	out := map[string]bool{}
	queue := make([]string, 0, len(seeds))
	for s := range seeds {
		out[s] = true
		queue = append(queue, s)
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, dep := range rev[cur] {
			if !out[dep] {
				out[dep] = true
				queue = append(queue, dep)
			}
		}
	}
	return out
}

func Reverse(forward map[string][]string) map[string][]string {
	rev := map[string][]string{}
	for from, tos := range forward {
		for _, to := range tos {
			if to == "" {
				continue
			}
			rev[to] = append(rev[to], from)
		}
	}
	return rev
}
