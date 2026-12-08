package domain

// TreeNode is one row of a parent/child list (cost heads, areas). Parent is
// "" for a root.
type TreeNode struct {
	ID     string
	Parent string
}

// FlatNode places nodes[Index] at Depth in a depth-first listing.
type FlatNode struct {
	Index int
	Depth int
}

// FlattenTree returns nodes in depth-first order, keeping the input order
// among siblings. A node whose parent is missing is shown as a root, and a
// cycle cannot hide a node: every node appears exactly once.
func FlattenTree(nodes []TreeNode) []FlatNode {
	present := make(map[string]bool, len(nodes))
	for _, n := range nodes {
		present[n.ID] = true
	}
	children := map[string][]int{}
	var roots []int
	for i, n := range nodes {
		if n.Parent == "" || !present[n.Parent] {
			roots = append(roots, i)
		} else {
			children[n.Parent] = append(children[n.Parent], i)
		}
	}
	out := make([]FlatNode, 0, len(nodes))
	seen := make([]bool, len(nodes))
	var walk func(i, depth int)
	walk = func(i, depth int) {
		if seen[i] {
			return
		}
		seen[i] = true
		out = append(out, FlatNode{Index: i, Depth: depth})
		for _, c := range children[nodes[i].ID] {
			walk(c, depth+1)
		}
	}
	for _, r := range roots {
		walk(r, 0)
	}
	for i := range nodes { // nodes caught in a cycle
		if !seen[i] {
			walk(i, 0)
		}
	}
	return out
}

// MoveSibling returns ids with id swapped with its neighbour above (up) or
// below. changed is false when id is missing or already at that end.
func MoveSibling(ids []string, id string, up bool) (out []string, changed bool) {
	out = append([]string(nil), ids...)
	for i, v := range out {
		if v != id {
			continue
		}
		j := i + 1
		if up {
			j = i - 1
		}
		if j < 0 || j >= len(out) {
			return out, false
		}
		out[i], out[j] = out[j], out[i]
		return out, true
	}
	return out, false
}
