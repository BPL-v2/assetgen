package trees

import (
	"encoding/json"
	"strconv"
)

// Edge describes how a PoE2 connection is drawn. An Orbit of 0 means a straight line, anything
// else an arc around (OrbitX, OrbitY). 0.4 - 0.5 export these as a top-level "edges" list,
// 1.0+ as per-node "connections" (without From).
type Edge struct {
	From   FlexString `json:"from"`
	To     FlexString `json:"to"`
	Orbit  *float64   `json:"orbit"`
	OrbitX float64    `json:"orbitX"`
	OrbitY float64    `json:"orbitY"`
}

func (e Edge) IsArc() bool {
	return e.Orbit != nil && *e.Orbit != 0
}

// FlexString decodes either a JSON string or number into a string ("root" vs 42761).
type FlexString string

func (f *FlexString) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		*f = FlexString(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(data, &n); err != nil {
		return err
	}
	*f = FlexString(n.String())
	return nil
}

// HasNodeCoordinates reports whether nodes carry absolute positions, which is the case for PoE2 trees.
func (t *Tree) HasNodeCoordinates() bool {
	for _, node := range t.Nodes {
		if node.X != nil {
			return true
		}
	}
	return false
}

// PreparePoe2Tree resolves ascendancy names, collects edge drawing info and computes the bounds.
// PoE2 already places ascendancies around the main tree, so nothing is moved.
func PreparePoe2Tree(t *Tree) {
	ascendancyNames := map[string]string{}
	for _, class := range t.Classes {
		for _, asc := range class.Ascendancies {
			ascendancyNames[asc.Id] = asc.Name
		}
	}

	t.edgeInfo = map[[2]string]Edge{}
	for _, edge := range t.Edges {
		if edge.Orbit == nil { // no drawing info, fall back to the default rules
			continue
		}
		t.edgeInfo[[2]string{string(edge.From), string(edge.To)}] = edge
	}

	first := true
	var minX, minY, maxX, maxY float64
	for nodeId, node := range t.Nodes {
		for _, conn := range node.Connections {
			if conn.Orbit == nil {
				continue
			}
			t.edgeInfo[[2]string{nodeId, string(conn.To)}] = conn
		}
		if node.AscendancyId != nil {
			name := ascendancyNames[*node.AscendancyId]
			if name == "" { // unreleased ascendancies have no name yet
				name = *node.AscendancyId
			}
			node.AscendancyName = &name
			t.Nodes[nodeId] = node
		}
		if !node.ShouldDraw() || node.X == nil || node.Y == nil {
			continue
		}
		x, y := *node.X, *node.Y
		if first {
			minX, maxX, minY, maxY = x, x, y, y
			first = false
		}
		minX, maxX = min(minX, x), max(maxX, x)
		minY, maxY = min(minY, y), max(maxY, y)
	}
	t.MinX = int(minX) - 200
	t.MinY = int(minY) - 200
	t.MaxX = int(maxX) + 200
	t.MaxY = int(maxY) + 200
}

// EdgeInfo returns the explicit drawing info for the connection between two nodes, in either direction.
func (t *Tree) EdgeInfo(n1, n2 Node) (Edge, bool) {
	a, b := strconv.Itoa(n1.Skill), strconv.Itoa(n2.Skill)
	if e, ok := t.edgeInfo[[2]string{a, b}]; ok {
		return e, true
	}
	e, ok := t.edgeInfo[[2]string{b, a}]
	return e, ok
}
