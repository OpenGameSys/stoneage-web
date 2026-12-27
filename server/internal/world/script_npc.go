package world

import (
	"fmt"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/script"
)

const (
	scriptNpcIDBase     = 3_000_000
	defaultRoamRadius   = 4
	maxScriptRoamRadius = 32
)

// isBuildingFootprint returns true if (x, y) on f falls inside the multi-tile footprint
// (expanding +x by XSize and -y by YSize) of an unwalkable map object (house, tree, fence, etc.).
func (w *World) isBuildingFootprint(f *data.Floor, x, y int) bool {
	if f == nil || !f.In(x, y) {
		return true
	}
	if w.scriptFootprints == nil {
		w.scriptFootprints = map[int][]bool{}
	}
	foot, ok := w.scriptFootprints[f.ID]
	if !ok {
		foot = w.game.Tiles.BuildingFootprint(f)
		w.scriptFootprints[f.ID] = foot
	}
	if len(foot) != f.W*f.H {
		return false
	}
	return foot[y*f.W+x]
}

// isTerrainOpenForScript checks bounds, base tile/object walkability, and multi-tile building footprints.
func (w *World) isTerrainOpenForScript(f *data.Floor, x, y int) bool {
	return f != nil && f.In(x, y) && w.game.Tiles.Walkable(f, x, y) && !w.isBuildingFootprint(f, x, y)
}

// nearWarp returns true if any tile within Chebyshev distance margin of (x, y) is a warp point.
func (w *World) nearWarp(floor, x, y, margin int) bool {
	for dy := -margin; dy <= margin; dy++ {
		for dx := -margin; dx <= margin; dx++ {
			if _, warp := w.game.WarpAt(floor, x+dx, y+dy); warp {
				return true
			}
		}
	}
	return false
}

// hasEntityAt returns true if any visible entity on floor (other than ignoreID) occupies (x, y).
func (w *World) hasEntityAt(floor, x, y, ignoreID int) bool {
	for _, o := range w.floors[floor] {
		if !o.hidden() && o.id != ignoreID && o.x == x && o.y == y {
			return true
		}
	}
	return false
}

// spawnScriptNPC spawns a dynamic Lua-backed NPC at (spec.Floor, spec.X, spec.Y).
// Entity occupancy is intentionally not rejected so Reload() overlap preserves exact coordinates.
func (w *World) spawnScriptNPC(spec script.NpcSpec) (int, error) {
	f := w.game.Floors[spec.Floor]
	if f == nil {
		return 0, fmt.Errorf("invalid floor %d", spec.Floor)
	}
	if !f.In(spec.X, spec.Y) {
		return 0, fmt.Errorf("position (%d,%d) out of bounds on floor %d", spec.X, spec.Y, spec.Floor)
	}
	if !w.game.Tiles.Walkable(f, spec.X, spec.Y) {
		return 0, fmt.Errorf("tile (%d,%d) on floor %d is not walkable", spec.X, spec.Y, spec.Floor)
	}
	if w.isBuildingFootprint(f, spec.X, spec.Y) {
		return 0, fmt.Errorf("tile (%d,%d) on floor %d is inside building footprint", spec.X, spec.Y, spec.Floor)
	}
	if _, warp := w.game.WarpAt(spec.Floor, spec.X, spec.Y); warp {
		return 0, fmt.Errorf("tile (%d,%d) on floor %d is a warp", spec.X, spec.Y, spec.Floor)
	}
	dir := spec.Dir
	if dir < 0 || dir > 7 {
		dir = 0
	}
	if w.nextScriptNpcID < scriptNpcIDBase {
		w.nextScriptNpcID = scriptNpcIDBase
	}
	id := w.nextScriptNpcID
	w.nextScriptNpcID++

	if w.scriptNPCs == nil {
		w.scriptNPCs = map[int]*entity{}
	}
	npcData := &data.NPC{
		Name:     spec.Name,
		Sprite:   spec.Sprite,
		Floor:    spec.Floor,
		X:        spec.X,
		Y:        spec.Y,
		X1:       spec.X, // Patrol home anchor X
		Y1:       spec.Y, // Patrol home anchor Y
		Dir:      dir,
		Function: "Lua",
	}
	e := &entity{
		id:     id,
		kind:   "npc",
		name:   spec.Name,
		sprite: spec.Sprite,
		floor:  spec.Floor,
		x:      spec.X,
		y:      spec.Y,
		dir:    dir,
		npc:    npcData,
	}
	w.scriptNPCs[id] = e
	w.addToFloor(e)
	w.announce(e)
	return id, nil
}

// despawnScriptNPC removes a dynamic Lua NPC from its floor and clears any open windows bound to it.
func (w *World) despawnScriptNPC(npcID int) {
	n := w.scriptNPCs[npcID]
	if n == nil {
		return
	}
	for _, p := range w.players {
		if p.window != nil && p.window.npc == npcID {
			p.window = nil
		}
	}
	w.removeFromFloor(n)
	delete(w.scriptNPCs, npcID)
}

// moveScriptNPC repositions a dynamic Lua NPC to (floor, x, y, dir), updating its home anchor and visibility.
func (w *World) moveScriptNPC(npcID, floor, x, y, dir int) bool {
	n := w.scriptNPCs[npcID]
	if n == nil {
		return false
	}
	f := w.game.Floors[floor]
	if !w.isTerrainOpenForScript(f, x, y) {
		return false
	}
	if _, warp := w.game.WarpAt(floor, x, y); warp {
		return false
	}
	if dir < 0 || dir > 7 {
		dir = n.dir
	}
	if n.floor != floor {
		for _, p := range w.players {
			if p.window != nil && p.window.npc == npcID {
				p.window = nil
			}
		}
		w.removeFromFloor(n)
		n.floor, n.x, n.y, n.dir = floor, x, y, dir
		n.npc.Floor, n.npc.X, n.npc.Y, n.npc.X1, n.npc.Y1, n.npc.Dir = floor, x, y, x, y, dir
		w.addToFloor(n)
		w.announce(n)
		return true
	}
	n.x, n.y, n.dir = x, y, dir
	n.npc.X, n.npc.Y, n.npc.X1, n.npc.Y1, n.npc.Dir = x, y, x, y, dir
	w.broadcastMove(n)
	return true
}

// canStepScriptNPC validates a 1-tile walk step from n's current position in direction dir (0..7):
//  1. Target tile is walkable and outside multi-tile building footprints.
//  2. Target tile is not a warp and keeps a 1-tile doorway buffer around warps.
//  3. Target tile is unoccupied by players, other NPCs, or ground entities.
//  4. For diagonal directions (even dir: 0, 2, 4, 6), both adjacent orthogonal shoulder tiles
//     must also be walkable and outside building footprints to prevent diagonal corner-cutting.
func (w *World) canStepScriptNPC(n *entity, dir int) (int, int, bool) {
	if n == nil || dir < 0 || dir > 7 {
		return 0, 0, false
	}
	f := w.game.Floors[n.floor]
	nx, ny := n.x+MOVE[dir][0], n.y+MOVE[dir][1]
	if !w.isTerrainOpenForScript(f, nx, ny) {
		return 0, 0, false
	}
	if w.nearWarp(n.floor, nx, ny, 1) {
		return 0, 0, false
	}
	if w.hasEntityAt(n.floor, nx, ny, n.id) {
		return 0, 0, false
	}
	if dir%2 == 0 {
		d1, d2 := (dir+1)&7, (dir+7)&7
		if !w.isTerrainOpenForScript(f, n.x+MOVE[d1][0], n.y+MOVE[d1][1]) ||
			!w.isTerrainOpenForScript(f, n.x+MOVE[d2][0], n.y+MOVE[d2][1]) {
			return 0, 0, false
		}
	}
	return nx, ny, true
}

// npcBusyScript returns true when the dynamic NPC is in combat or a player has an open dialog window with it.
func (w *World) npcBusyScript(npcID int) bool {
	if w.npcInBattleScript(npcID) {
		return true
	}
	for _, p := range w.players {
		if p.window != nil && p.window.npc == npcID {
			return true
		}
	}
	return false
}

// stepScriptNPC walks a dynamic NPC 1 adjacent tile in dir (0..7) with full obstacle/corner/entity checks.
func (w *World) stepScriptNPC(npcID, dir int) bool {
	n := w.scriptNPCs[npcID]
	if n == nil || w.npcBusyScript(npcID) {
		return false
	}
	nx, ny, ok := w.canStepScriptNPC(n, dir)
	if !ok {
		return false
	}
	n.x, n.y, n.dir = nx, ny, dir
	n.npc.X, n.npc.Y, n.npc.Dir = nx, ny, dir
	w.broadcastMove(n)
	return true
}

// turnScriptNPC rotates a dynamic NPC in place and broadcasts ObjTurn to nearby players.
func (w *World) turnScriptNPC(npcID, dir int) bool {
	n := w.scriptNPCs[npcID]
	if n == nil || dir < 0 || dir > 7 || w.npcBusyScript(npcID) {
		return false
	}
	if n.dir == dir {
		return true
	}
	n.dir = dir
	n.npc.Dir = dir
	for _, o := range w.floors[n.floor] {
		if o != n && o.client != nil && o.visible[n.id] {
			o.client.Send(&proto.ObjTurn{ID: n.id, Dir: dir})
		}
	}
	return true
}

// roamScriptNPC moves a dynamic NPC 1 natural patrol step within Chebyshev radius of (anchorX, anchorY).
// If anchorX < 0 or anchorY < 0, the NPC's initial spawn anchor is used.
func (w *World) roamScriptNPC(npcID, anchorX, anchorY, radius int) bool {
	n := w.scriptNPCs[npcID]
	if n == nil || w.npcBusyScript(npcID) {
		return false
	}
	if anchorX < 0 || anchorY < 0 {
		anchorX, anchorY = n.npc.X1, n.npc.Y1
	}
	if radius <= 0 {
		radius = defaultRoamRadius
	} else if radius > maxScriptRoamRadius {
		radius = maxScriptRoamRadius
	}

	// Build candidate directions: 65% bias toward forward / ±45° for smooth strolls, followed by remaining shuffled dirs.
	var dirs [8]int
	count := 0
	used := [8]bool{}
	if w.rnd.IntN(100) < 65 {
		front := [3]int{n.dir & 7, (n.dir + 1) & 7, (n.dir + 7) & 7}
		for i := len(front) - 1; i > 0; i-- {
			j := w.rnd.IntN(i + 1)
			front[i], front[j] = front[j], front[i]
		}
		for _, d := range front {
			dirs[count] = d
			count++
			used[d] = true
		}
	}
	var rest [8]int
	rn := 0
	for d := 0; d < 8; d++ {
		if !used[d] {
			rest[rn] = d
			rn++
		}
	}
	for i := rn - 1; i > 0; i-- {
		j := w.rnd.IntN(i + 1)
		rest[i], rest[j] = rest[j], rest[i]
	}
	for i := 0; i < rn; i++ {
		dirs[count] = rest[i]
		count++
	}

	curDist := max(abs(n.x-anchorX), abs(n.y-anchorY))
	for _, d := range dirs {
		nx, ny, ok := w.canStepScriptNPC(n, d)
		if !ok {
			continue
		}
		nextDist := max(abs(nx-anchorX), abs(ny-anchorY))
		if nextDist <= radius || nextDist < curDist {
			n.x, n.y, n.dir = nx, ny, d
			n.npc.X, n.npc.Y, n.npc.Dir = nx, ny, d
			w.broadcastMove(n)
			return true
		}
	}
	// Boxed in on all 8 sides: turn in place instead of clipping through obstacles.
	w.turnScriptNPC(npcID, w.rnd.IntN(8))
	return false
}

// sayScriptNPC sends an NPC chat bubble & message to all players on the NPC's floor who can see it.
func (w *World) sayScriptNPC(npcID int, text string) {
	n := w.scriptNPCs[npcID]
	if n == nil {
		return
	}
	msg := &proto.NpcTalk{ID: n.id, Name: n.name, Text: text}
	for _, o := range w.floors[n.floor] {
		if o.client != nil && o.visible[n.id] {
			o.client.Send(msg)
		}
	}
}

// findFreeScriptTile searches within Chebyshev radius around (x, y) for a walkable, building-free,
// warp-free, unoccupied tile. When radius > 0, it also keeps a 1-tile buffer away from warps.
func (w *World) findFreeScriptTile(floor, x, y, radius int) (int, int, bool) {
	f := w.game.Floors[floor]
	if f == nil {
		return 0, 0, false
	}
	if radius < 0 {
		radius = 0
	}
	if radius > 64 {
		radius = 64
	}
	occupied := make(map[[2]int]bool, len(w.floors[floor]))
	for _, o := range w.floors[floor] {
		if !o.hidden() {
			occupied[[2]int{o.x, o.y}] = true
		}
	}
	warpMargin := 0
	if radius > 0 {
		warpMargin = 1
	}
	isFree := func(tx, ty int) bool {
		if !w.isTerrainOpenForScript(f, tx, ty) {
			return false
		}
		if w.nearWarp(floor, tx, ty, warpMargin) {
			return false
		}
		return !occupied[[2]int{tx, ty}]
	}
	if isFree(x, y) {
		return x, y, true
	}
	for r := 1; r <= radius; r++ {
		for dx := -r; dx <= r; dx++ {
			if isFree(x+dx, y-r) {
				return x + dx, y - r, true
			}
			if isFree(x+dx, y+r) {
				return x + dx, y + r, true
			}
		}
		for dy := -r + 1; dy <= r-1; dy++ {
			if isFree(x-r, y+dy) {
				return x - r, y + dy, true
			}
			if isFree(x+r, y+dy) {
				return x + r, y + dy, true
			}
		}
	}
	return 0, 0, false
}

func (w *World) npcPosScript(npcID int) (script.NpcPos, bool) {
	n := w.scriptNPCs[npcID]
	if n == nil {
		return script.NpcPos{}, false
	}
	return script.NpcPos{Floor: n.floor, X: n.x, Y: n.y, Dir: n.dir}, true
}

func (w *World) npcInBattleScript(npcID int) bool {
	n := w.scriptNPCs[npcID]
	if n == nil {
		return false
	}
	for _, p := range w.players {
		if p.fight != nil && p.fight.room != nil && p.fight.room.npc == n {
			return true
		}
	}
	return false
}
