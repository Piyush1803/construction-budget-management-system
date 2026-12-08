package domain

import (
	"reflect"
	"testing"
)

func TestFlattenTree(t *testing.T) {
	// Input is in sort order; children may come before their parents.
	nodes := []TreeNode{
		{ID: "c1", Parent: "b"},
		{ID: "a"},
		{ID: "b"},
		{ID: "a1", Parent: "a"},
		{ID: "a2", Parent: "a"},
		{ID: "orphan", Parent: "missing"},
		{ID: "c1x", Parent: "c1"},
	}
	got := FlattenTree(nodes)
	want := []FlatNode{
		{Index: 1, Depth: 0}, {Index: 3, Depth: 1}, {Index: 4, Depth: 1},
		{Index: 2, Depth: 0}, {Index: 0, Depth: 1}, {Index: 6, Depth: 2},
		{Index: 5, Depth: 0},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("FlattenTree = %v, want %v", got, want)
	}
}

func TestFlattenTreeSurvivesCycles(t *testing.T) {
	got := FlattenTree([]TreeNode{{ID: "x", Parent: "y"}, {ID: "y", Parent: "x"}})
	if len(got) != 2 {
		t.Fatalf("every node must appear once, got %v", got)
	}
}

func TestMoveSibling(t *testing.T) {
	ids := []string{"a", "b", "c"}
	tests := []struct {
		id      string
		up      bool
		want    []string
		changed bool
	}{
		{"b", true, []string{"b", "a", "c"}, true},
		{"b", false, []string{"a", "c", "b"}, true},
		{"a", true, []string{"a", "b", "c"}, false},
		{"c", false, []string{"a", "b", "c"}, false},
		{"zz", true, []string{"a", "b", "c"}, false},
	}
	for _, tt := range tests {
		got, changed := MoveSibling(ids, tt.id, tt.up)
		if !reflect.DeepEqual(got, tt.want) || changed != tt.changed {
			t.Errorf("MoveSibling(%s, up=%v) = %v %v, want %v %v", tt.id, tt.up, got, changed, tt.want, tt.changed)
		}
	}
	if ids[0] != "a" || ids[1] != "b" {
		t.Error("MoveSibling must not modify its input")
	}
}
