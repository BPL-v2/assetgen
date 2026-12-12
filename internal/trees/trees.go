// Package trees downloads GGG's passive/atlas tree exports and renders them into SVGs and compact JSON.
package trees

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	svg "github.com/ajstarks/svgo"
)

// Options configures a Generate run.
type Options struct {
	// CacheDir holds the raw downloaded tree exports. They are kept between runs so only new tags are fetched.
	CacheDir string
	// OutDir receives <game>/trees/svg/<kind>/<version>.svg and <game>/trees/json/<kind>/<version>.json,
	// e.g. poe1/trees/svg/atlas/3.25.svg.
	OutDir string
	// Download fetches new tree versions before generating. Disable to work offline from the cache.
	Download bool
	// Workers is the number of parallel downloads.
	Workers int
	// Log receives progress output. Nil discards it.
	Log io.Writer
}

// Generate downloads new trees (if enabled) and renders every cached tree into OutDir.
func Generate(opts Options) error {
	logw := opts.Log
	if logw == nil {
		logw = io.Discard
	}
	if opts.Download {
		if err := DownloadAllTrees(opts.CacheDir, opts.Workers, logw); err != nil {
			return err
		}
	}

	for _, t := range treeOutputs {
		srcDir := filepath.Join(opts.CacheDir, t.srcDir)
		svgDir := filepath.Join(opts.OutDir, t.game, "trees", "svg", t.kind)
		jsonDir := filepath.Join(opts.OutDir, t.game, "trees", "json", t.kind)
		for _, dir := range []string{svgDir, jsonDir} {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return err
			}
		}
		entries, err := os.ReadDir(srcDir)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		// An empty source would make sync delete every committed tree of this kind, so refuse instead.
		rendered := 0
		for _, file := range entries {
			name := file.Name()
			if !strings.HasSuffix(name, ".json") {
				continue
			}
			rendered++
			fmt.Fprintf(logw, "rendering %s/%s\n", t.kind, name)
			src := filepath.Join(srcDir, name)
			if err := DrawTree(src, filepath.Join(svgDir, strings.TrimSuffix(name, ".json")+".svg"), logw); err != nil {
				return fmt.Errorf("%s: %w", src, err)
			}
			if err := SaveCompactJson(src, filepath.Join(jsonDir, name)); err != nil {
				return fmt.Errorf("%s: %w", src, err)
			}
		}
		if rendered == 0 {
			return fmt.Errorf("no cached %s %s trees in %s (run without --offline to download them)", t.game, t.kind, srcDir)
		}
	}
	return nil
}

// treeOutputs maps a cache subdirectory (see treeRepos) to the game and kind used in OutDir.
var treeOutputs = []struct{ srcDir, game, kind string }{
	{"atlastree", "poe1", "atlas"},
	{"skilltree", "poe1", "passives"},
	{"poe2skilltree", "poe2", "passives"},
}

// OwnedPaths are the subdirectories of OutDir that Generate writes. Everything else in OutDir is left alone.
var OwnedPaths = []string{"poe1/trees", "poe2/trees"}

type TreeDrawer struct {
	s    *svg.SVG
	Tree Tree
}

func HasOverlap[T comparable](x, y []T) bool {
	set := make(map[T]struct{})
	for _, item := range x {
		set[item] = struct{}{}
	}
	for _, item := range y {
		if _, exists := set[item]; exists {
			return true
		}
	}
	return false
}

func Intersect[T comparable](x, y []T) []T {
	set := make(map[T]struct{})
	for _, item := range x {
		set[item] = struct{}{}
	}
	intersection := make([]T, 0)
	for _, item := range y {
		if _, exists := set[item]; exists {
			intersection = append(intersection, item)
		}
	}
	return intersection
}

func MoveAscendancyTrees(Tree *Tree) {
	ascendancyStarts := make([]string, 0)
	bloodlineStarts := make([]string, 0)
	ascendancyMap := make(map[string][]string)
	bloodlineMap := make(map[string][]string)
	minx, miny, maxx, maxy := 0, 0, 0, 0
	for nodeid, node := range Tree.Nodes {
		if node.AscendancyName != nil {
			if node.IsBloodline {
				bloodlineMap[*node.AscendancyName] = append(bloodlineMap[*node.AscendancyName], nodeid)
			} else {
				ascendancyMap[*node.AscendancyName] = append(ascendancyMap[*node.AscendancyName], nodeid)
			}
		}
		if node.IsAscendancyStart {
			if node.IsBloodline {
				bloodlineStarts = append(bloodlineStarts, nodeid)
			} else {
				ascendancyStarts = append(ascendancyStarts, nodeid)
			}
		}
		if node.ShouldDraw() && node.AscendancyName == nil {
			x, y, err := GetCoordinates(node, *Tree)
			if err != nil {
				continue
			}
			if x < minx {
				minx = x
			}
			if x > maxx {
				maxx = x
			}
			if y < miny {
				miny = y
			}
			if y > maxy {
				maxy = y
			}
		}

	}
	Tree.MinX = minx - 200
	Tree.MinY = miny - 200
	Tree.MaxX = maxx + 200
	Tree.MaxY = maxy + 200

	ascendancyCenterGroups := make([]string, 0)
	bloodlineCenterGroups := make([]string, 0)
	ascendancyToGroups := make(map[string][]string)
	bloodlineToGroups := make(map[string][]string)
	for groupId, group := range Tree.Groups {
		for ascendancyName, nodeids := range ascendancyMap {
			if HasOverlap(group.Nodes, nodeids) {
				ascendancyToGroups[ascendancyName] = append(ascendancyToGroups[ascendancyName], groupId)
				if HasOverlap(group.Nodes, ascendancyStarts) {
					ascendancyCenterGroups = append(ascendancyCenterGroups, groupId)
				}
			}
		}
		for bloodlineName, nodeids := range bloodlineMap {
			if HasOverlap(group.Nodes, nodeids) {
				bloodlineToGroups[bloodlineName] = append(bloodlineToGroups[bloodlineName], groupId)
				if HasOverlap(group.Nodes, bloodlineStarts) {
					bloodlineCenterGroups = append(bloodlineCenterGroups, groupId)
				}
			}
		}
	}
	dist := 1000.0
	centerX, centerY := float64(Tree.MaxX)-dist, -float64(Tree.MaxY)+dist
	for _, groupIds := range ascendancyToGroups {
		largest := Intersect(groupIds, ascendancyCenterGroups)[0]
		largestGroup := Tree.Groups[largest]
		for _, groupId := range groupIds {
			group := Tree.Groups[groupId]
			group.X = centerX + (group.X - largestGroup.X)
			group.Y = centerY + (group.Y - largestGroup.Y)
			Tree.Groups[groupId] = group
		}
	}
	centerX, centerY = float64(Tree.MinX)+dist, -float64(Tree.MaxY)+dist
	for _, groupIds := range bloodlineToGroups {
		largest := Intersect(groupIds, bloodlineCenterGroups)[0]
		largestGroup := Tree.Groups[largest]
		for _, groupId := range groupIds {
			group := Tree.Groups[groupId]
			group.X = centerX + (group.X - largestGroup.X)
			group.Y = centerY + (group.Y - largestGroup.Y)
			Tree.Groups[groupId] = group
		}
	}
}

func GetCoordinates(node Node, tree Tree) (int, int, error) {
	if node.X != nil && node.Y != nil {
		return int(*node.X), int(*node.Y), nil
	}
	if node.Group == 0 {
		return 0, 0, fmt.Errorf("node has no group")
	}
	group, exists := tree.Groups[fmt.Sprintf("%d", node.Group)]
	if !exists {
		return 0, 0, fmt.Errorf("group %d does not exist", node.Group)
	}
	radius := tree.Constants.OrbitRadii[node.Orbit]
	angle := GetOrbitAngle(node.OrbitIndex, tree.Constants.SkillsPerOrbit[node.Orbit])
	x := int(group.X + float64(radius)*math.Sin(angle))
	y := int(group.Y - float64(radius)*math.Cos(angle))

	return x, y, nil
}

func (d *TreeDrawer) DrawNode(node Node) {
	if !node.ShouldDraw() {
		return
	}
	classes := []string{}
	extras := []string{}
	if !node.HasConnections() {
		classes = append(classes, "isolated")
	}
	if node.AscendancyName != nil {
		classes = append(classes, "ascendancy")
		extras = append(extras, *node.AscendancyName)
	}
	if node.IsNotable {
		d.DrawPassive(node, 50, classes, extras)
	} else if node.IsKeystone || node.IsWormhole {
		classes = append(classes, "keystone")
		d.DrawPassive(node, 80, classes, extras)
	} else if node.IsMastery {
		classes = append(classes, "mastery")
		extras = append(extras, *node.Name)
		d.DrawPassive(node, 30, classes, extras)
	} else {
		d.DrawPassive(node, 30, classes, extras)
	}
}

func (d *TreeDrawer) DrawPassive(node Node, radius int, cls []string, extras []string) {
	x, y, err := d.GetCoordinates(node)
	if err != nil {
		return
	}
	attr := fmt.Sprintf("id=\"n-%d\"", node.Skill)
	if len(cls) > 0 {
		attr += fmt.Sprintf(" class=\"%s\"", strings.Join(cls, " "))
	}
	if len(extras) > 0 {
		attr += fmt.Sprintf(" data-extras=\"%s\"", strings.Join(extras, ","))
	}
	d.s.Circle(x, y, radius, attr)
}

func (d *TreeDrawer) DrawConnections(node Node) {
	if node.GrantedPassivePoints == 2 {
		return
	}
	for _, neighbourId := range node.Out {
		neighbour := d.Tree.Nodes[neighbourId]
		d.DrawConnection(node, neighbour)
	}
}

func (d *TreeDrawer) DrawConnection(node1 Node, node2 Node) {
	if !node1.ShouldDraw() || !node2.ShouldDraw() || !node1.ShouldConnectTo(node2) {
		return
	}
	attr := fmt.Sprintf("id=\"c-%d-%d\"", node1.Skill, node2.Skill)
	if node1.AscendancyName != nil {
		attr += fmt.Sprintf(" class=\"ascendancy\" data-extras=\"%s\"", *node1.AscendancyName)
	}
	if node1.X != nil { // PoE2
		if node1.HideConnection || node2.HideConnection {
			return
		}
		// e.g. Pathfinder's "Path of the X" options link to main tree nodes far away; not a drawn edge
		if (node1.AscendancyId == nil) != (node2.AscendancyId == nil) ||
			(node1.AscendancyId != nil && *node1.AscendancyId != *node2.AscendancyId) {
			return
		}
		if edge, ok := d.Tree.EdgeInfo(node1, node2); ok {
			if edge.IsArc() {
				d.DrawArcAround(node1, node2, edge.OrbitX, edge.OrbitY, attr)
			} else {
				d.DrawLine(node1, node2, attr)
			}
			return
		}
		if node1.Group == node2.Group && node1.Orbit == node2.Orbit && node1.Orbit > 0 {
			group := d.Tree.Groups[strconv.Itoa(node1.Group)]
			d.DrawArcAround(node1, node2, group.X, group.Y, attr)
		} else {
			d.DrawLine(node1, node2, attr)
		}
		return
	}
	if node1.Group == node2.Group && node1.Orbit == node2.Orbit {
		d.DrawArc(node1, node2, attr)
	} else {
		d.DrawLine(node1, node2, attr)
	}
}

func (d *TreeDrawer) DrawLine(node1 Node, node2 Node, attr string) {
	x1, y1, err := d.GetCoordinates(node1)
	if err != nil {
		return
	}
	x2, y2, err := d.GetCoordinates(node2)
	if err != nil {
		return
	}
	d.s.Line(x1, y1, x2, y2, attr)
}

func (d *TreeDrawer) DrawArc(node1 Node, node2 Node, attr string) {
	x1, y1, err := d.GetCoordinates(node1)
	if err != nil {
		return
	}
	x2, y2, err := d.GetCoordinates(node2)
	if err != nil {
		return
	}

	radius := d.Tree.Constants.OrbitRadii[node1.Orbit]
	node1Angle := GetOrbitAngle(node1.OrbitIndex, d.Tree.Constants.SkillsPerOrbit[node1.Orbit])
	node2Angle := GetOrbitAngle(node2.OrbitIndex, d.Tree.Constants.SkillsPerOrbit[node2.Orbit])

	angleDiff := node2Angle - node1Angle
	if angleDiff > math.Pi {
		angleDiff -= 2 * math.Pi
	} else if angleDiff < -math.Pi {
		angleDiff += 2 * math.Pi
	}

	largeArc := math.Abs(angleDiff) > math.Pi
	sweep := angleDiff > 0
	d.s.Arc(x1, y1, radius, radius, 0, largeArc, sweep, x2, y2, attr)
}

// DrawArcAround draws the shorter arc between two nodes with absolute coordinates around (cx, cy).
func (d *TreeDrawer) DrawArcAround(node1 Node, node2 Node, cx, cy float64, attr string) {
	if node1.X == nil || node2.X == nil {
		return
	}
	x1, y1, x2, y2 := *node1.X, *node1.Y, *node2.X, *node2.Y
	radius := int(math.Round(math.Hypot(x1-cx, y1-cy)))
	angleDiff := math.Atan2(y2-cy, x2-cx) - math.Atan2(y1-cy, x1-cx)
	if angleDiff > math.Pi {
		angleDiff -= 2 * math.Pi
	} else if angleDiff < -math.Pi {
		angleDiff += 2 * math.Pi
	}
	d.s.Arc(int(x1), int(y1), radius, radius, 0, false, angleDiff > 0, int(x2), int(y2), attr)
}

func (d *TreeDrawer) GetCoordinates(node Node) (int, int, error) {
	return GetCoordinates(node, d.Tree)
}

func (d *TreeDrawer) DrawGroup(group Group) {
	for _, orbit := range group.Orbits {
		radius := d.Tree.Constants.OrbitRadii[orbit]
		d.s.Circle(int(group.X), int(group.Y), radius, "fill:none;stroke:green")
	}
}

func SaveCompactJson(fileName string, outFileName string) error {
	data, err := os.ReadFile(fileName)
	if err != nil {
		return err
	}
	compactTree := CompactTree{}
	if err := json.Unmarshal(data, &compactTree); err != nil {
		return err
	}
	tree := Tree{}
	if err := json.Unmarshal(data, &tree); err != nil {
		return err
	}
	for _, node := range tree.Nodes {
		if node.IsMastery {
			for _, masteryeffect := range node.MasteryEffects {
				compactTree.Nodes[fmt.Sprint(masteryeffect.Effect)] = CompactNode{
					Name:  node.Name,
					Stats: masteryeffect.Stats,
				}
			}
		}
	}
	outFile, err := os.Create(outFileName)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(outFile)
	encoder.SetIndent("", "")
	if err := encoder.Encode(compactTree); err != nil {
		outFile.Close()
		return err
	}
	return outFile.Close()
}

// DrawTree renders the tree export at fileName as an SVG into out. Ascendancy and bloodline node
// lists are written to logw.
func DrawTree(fileName string, out string, logw io.Writer) error {
	data, err := os.ReadFile(fileName)
	if err != nil {
		return err
	}
	tree := Tree{}
	if err := json.Unmarshal(data, &tree); err != nil {
		return err
	}
	if tree.HasNodeCoordinates() {
		PreparePoe2Tree(&tree)
	} else {
		MoveAscendancyTrees(&tree)
	}

	outFile, err := os.Create(out)
	if err != nil {
		return err
	}

	s := svg.New(outFile)
	s.Startraw(fmt.Sprintf("viewBox=\"%d %d %d %d\"", tree.MinX, tree.MinY, tree.MaxX-tree.MinX, tree.MaxY-tree.MinY))

	drawer := &TreeDrawer{
		s:    s,
		Tree: tree,
	}

	nodeids := make([]string, 0, len(drawer.Tree.Nodes))
	for nodeid := range drawer.Tree.Nodes {
		nodeids = append(nodeids, nodeid)
	}
	sort.Slice(nodeids, func(i, j int) bool {
		intI, _ := strconv.Atoi(nodeids[i])
		intJ, _ := strconv.Atoi(nodeids[j])
		return intI < intJ
	})
	drawer.s.Gid("connections")
	for _, nodeid := range nodeids {
		node := drawer.Tree.Nodes[nodeid]
		drawer.DrawConnections(node)
	}
	drawer.s.Gend()
	drawer.s.Gid("nodes")
	for _, nodeid := range nodeids {
		node := drawer.Tree.Nodes[nodeid]
		drawer.DrawNode(node)
	}
	fmt.Fprintf(logw, "  ascendancy nodes: %s\n", drawer.Tree.AscendancyNodes())
	fmt.Fprintf(logw, "  bloodline nodes: %s\n", drawer.Tree.BloodlineNodes())

	drawer.s.Gend()
	drawer.s.End()
	return outFile.Close()
}
