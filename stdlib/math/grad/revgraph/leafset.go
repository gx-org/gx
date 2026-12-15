package revgraph

import (
	"maps"

	"github.com/gx-org/gx/build/ir"
	"github.com/gx-org/gx/stdlib/math/grad/special"
	"github.com/gx-org/gx/stdlib/math/grad/wrt"
)

// leafSet represents a set of parameter array leaves an expression depends on.
type leafSet map[*wrt.Array]bool

func (s leafSet) intersects(other leafSet) bool {
	for k := range s {
		if other[k] {
			return true
		}
	}
	return false
}

func (s leafSet) union(other leafSet) leafSet {
	if len(s) == 0 {
		return other
	}
	if len(other) == 0 {
		return s
	}
	// NOMUTANTS(AOR): Preallocation hint only; union elements match.
	res := make(leafSet, len(s)+len(other))
	maps.Copy(res, s)
	maps.Copy(res, other)
	return res
}

type leafCache struct {
	cached bool
	leaves leafSet
}

func (c *leafCache) getOrCompute(compute func() leafSet) leafSet {
	if c.cached {
		return c.leaves
	}
	c.leaves = compute()
	c.cached = true
	return c.leaves
}

type leafNode struct {
	leaves   leafSet
	children map[*ir.Field]*leafNode
}

func (n *leafNode) addField(field *ir.Field, arrays []*wrt.Array) (leafSet, []*wrt.Array) {
	if st, ok := ir.Underlying(field.Type()).(*ir.StructType); ok {
		child := &leafNode{children: make(map[*ir.Field]*leafNode)}
		var leaves leafSet
		for _, sub := range st.Fields.Fields() {
			var subLeaves leafSet
			subLeaves, arrays = child.addField(sub, arrays)
			leaves = leaves.union(subLeaves)
		}
		child.leaves = leaves
		n.children[field.Origin()] = child
		return leaves, arrays
	}
	arr := arrays[0]
	var leaves leafSet
	if !special.IsBoolType(arr.Type()) {
		leaves = leafSet{arr: true}
	}
	n.children[field.Origin()] = &leafNode{leaves: leaves}
	return leaves, arrays[1:]
}

// buildLeafTree indexes parameter field paths to their non-bool wrt.Array leaves.
func buildLeafTree(fType *ir.FuncType, wrts wrt.WRTs) *leafNode {
	arrays := wrts.Arrays()
	root := &leafNode{children: make(map[*ir.Field]*leafNode)}
	for _, list := range []*ir.FieldList{fType.Receiver, fType.Params} {
		for _, field := range list.Fields() {
			_, arrays = root.addField(field, arrays)
		}
	}
	return root
}

func (g *Graph) leavesForPath(path []*ir.Field) leafSet {
	cur := g.leafRoot
	for _, field := range path {
		cur = cur.children[field.Origin()]
		if cur == nil {
			return nil
		}
	}
	return cur.leaves
}
