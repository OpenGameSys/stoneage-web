package script

import (
	"sort"
	"time"

	rt "github.com/arnodel/golua/runtime"
)

type npcEntry struct {
	id        int
	despawned bool
	onTalk    rt.Value
}

type timerEntry struct {
	id       int
	interval time.Duration
	nextFire time.Time
	repeat   bool
	fn       rt.Value
	canceled bool
}

type windowCallback struct {
	token   uint64
	charID  int
	npcID   int
	kind    WindowKind
	options []string
	fn      rt.Value
}

type commandEntry struct {
	info CommandInfo
	fn   rt.Value
}

type registry struct {
	gen      uint64
	loading  bool
	active   bool
	disposed bool

	npcs     map[int]*npcEntry
	npcOrder []int

	nextTimerID int
	timers      map[int]*timerEntry

	pendingWindows   map[uint64]*windowCallback
	charPendingToken map[int]uint64

	eventHooks   map[string][]rt.Value
	itemHooks    map[int]rt.Value
	commands     map[string]*commandEntry
	commandOrder []string
	unloadHooks  []rt.Value
}

func newRegistry(gen uint64) *registry {
	return &registry{
		gen:              gen,
		loading:          true,
		npcs:             make(map[int]*npcEntry),
		nextTimerID:      1,
		timers:           make(map[int]*timerEntry),
		pendingWindows:   make(map[uint64]*windowCallback),
		charPendingToken: make(map[int]uint64),
		eventHooks:       make(map[string][]rt.Value),
		itemHooks:        make(map[int]rt.Value),
		commands:         make(map[string]*commandEntry),
	}
}

func (r *registry) registerNPC(npcID int) *npcEntry {
	ent := &npcEntry{id: npcID}
	r.npcs[npcID] = ent
	r.npcOrder = append(r.npcOrder, npcID)
	return ent
}

func (r *registry) markNPCDespawned(npcID int) bool {
	ent, ok := r.npcs[npcID]
	if !ok || ent.despawned {
		return false
	}
	ent.despawned = true
	ent.onTalk = rt.NilValue
	r.clearNPCWindows(npcID)
	return true
}

func (r *registry) activeNpcCount() int {
	n := 0
	for _, ent := range r.npcs {
		if !ent.despawned {
			n++
		}
	}
	return n
}

func (r *registry) addTimer(interval time.Duration, repeat bool, now time.Time, fn rt.Value) int {
	id := r.nextTimerID
	r.nextTimerID++
	r.timers[id] = &timerEntry{
		id:       id,
		interval: interval,
		nextFire: now.Add(interval),
		repeat:   repeat,
		fn:       fn,
	}
	return id
}

func (r *registry) cancelTimer(id int) bool {
	t, ok := r.timers[id]
	if !ok {
		return false
	}
	t.canceled = true
	delete(r.timers, id)
	return true
}

func (r *registry) activeTimerCount() int {
	n := 0
	for _, t := range r.timers {
		if !t.canceled {
			n++
		}
	}
	return n
}

func (r *registry) dueTimers(now time.Time) []*timerEntry {
	if len(r.timers) == 0 {
		return nil
	}
	var ids []int
	for id, t := range r.timers {
		if !t.canceled && !now.Before(t.nextFire) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	sort.Ints(ids)
	due := make([]*timerEntry, 0, len(ids))
	for _, id := range ids {
		t := r.timers[id]
		if !t.repeat {
			t.canceled = true
			delete(r.timers, id)
		} else {
			t.nextFire = now.Add(t.interval)
		}
		due = append(due, t)
	}
	return due
}

func (r *registry) registerWindow(tok uint64, charID, npcID int, kind WindowKind, options []string, fn rt.Value) {
	if prev, ok := r.charPendingToken[charID]; ok {
		delete(r.pendingWindows, prev)
	}
	r.pendingWindows[tok] = &windowCallback{
		token:   tok,
		charID:  charID,
		npcID:   npcID,
		kind:    kind,
		options: options,
		fn:      fn,
	}
	r.charPendingToken[charID] = tok
}

func (r *registry) cancelWindow(charID int, token uint64) {
	delete(r.pendingWindows, token)
	if cur, ok := r.charPendingToken[charID]; ok && cur == token {
		delete(r.charPendingToken, charID)
	}
}

func (r *registry) popWindow(charID int, token uint64) (*windowCallback, bool) {
	cb, ok := r.pendingWindows[token]
	if !ok || cb.charID != charID {
		return nil, false
	}
	delete(r.pendingWindows, token)
	if cur, ok := r.charPendingToken[charID]; ok && cur == token {
		delete(r.charPendingToken, charID)
	}
	return cb, true
}

func (r *registry) clearCharWindows(charID int) {
	if tok, ok := r.charPendingToken[charID]; ok {
		delete(r.pendingWindows, tok)
		delete(r.charPendingToken, charID)
	}
}

func (r *registry) clearNPCWindows(npcID int) {
	if npcID <= 0 {
		return
	}
	for tok, cb := range r.pendingWindows {
		if cb.npcID == npcID {
			delete(r.pendingWindows, tok)
			if cur, ok := r.charPendingToken[cb.charID]; ok && cur == tok {
				delete(r.charPendingToken, cb.charID)
			}
		}
	}
}

func (r *registry) registerCommand(name, desc string, gmOnly bool, fn rt.Value) {
	if existing, ok := r.commands[name]; ok {
		existing.info.Desc = desc
		existing.info.GMOnly = gmOnly
		existing.fn = fn
		return
	}
	r.commands[name] = &commandEntry{
		info: CommandInfo{
			Name:   name,
			Desc:   desc,
			GMOnly: gmOnly,
		},
		fn: fn,
	}
	r.commandOrder = append(r.commandOrder, name)
}

func (r *registry) commandsList(isGM bool) []CommandInfo {
	if len(r.commandOrder) == 0 {
		return nil
	}
	out := make([]CommandInfo, 0, len(r.commandOrder))
	for _, name := range r.commandOrder {
		cmd := r.commands[name]
		if cmd == nil {
			continue
		}
		if isGM || !cmd.info.GMOnly {
			out = append(out, cmd.info)
		}
	}
	return out
}

func (r *registry) clearAll() {
	r.disposed = true
	r.active = false
	r.loading = false
	for _, t := range r.timers {
		t.canceled = true
	}
	clear(r.timers)
	clear(r.pendingWindows)
	clear(r.charPendingToken)
	clear(r.eventHooks)
	clear(r.itemHooks)
	clear(r.commands)
	r.commandOrder = nil
	r.unloadHooks = nil
}
