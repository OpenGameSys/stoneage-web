package world

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/script"
)

// EnableScripts initializes the GoLua scripting engine on this World before World.Run starts.
func (w *World) EnableScripts(cfg script.Config) error {
	if cfg.ScriptsDir == "" {
		return nil
	}
	if cfg.Log == nil {
		cfg.Log = w.log
	}
	eng, err := script.NewEngine(cfg, &worldScriptHost{w: w})
	if err != nil {
		return err
	}
	if err := eng.Load(); err != nil {
		eng.Close()
		return err
	}
	w.scripts = eng
	return nil
}

// worldScriptHost adapts *World to script.Host without widening World's exported method surface.
type worldScriptHost struct {
	w *World
}

var _ script.Host = (*worldScriptHost)(nil)

func (h *worldScriptHost) LineName() string {
	return h.w.Name
}

func (h *worldScriptHost) Announce(text string, color int) {
	if color < 0 || color >= FontPalCount {
		color = colorYellow
	}
	msg := &proto.ChatMsg{Channel: "world", Text: text, Color: color}
	for _, p := range h.w.players {
		if p.client != nil {
			p.client.Send(msg)
		}
	}
}

func (h *worldScriptHost) OnlinePlayerIDs() []int {
	ids := make([]int, 0, len(h.w.players))
	for id := range h.w.players {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

func (h *worldScriptHost) FindPlayer(nameOrID string) (int, bool) {
	for _, p := range h.w.players {
		if p.name == nameOrID {
			return p.id, true
		}
	}
	if id, err := strconv.Atoi(nameOrID); err == nil {
		if p := h.w.players[id]; p != nil {
			return p.id, true
		}
	}
	return 0, false
}

func (h *worldScriptHost) FindFreeTile(floor, x, y, radius int) (int, int, bool) {
	return h.w.findFreeScriptTile(floor, x, y, radius)
}

func (h *worldScriptHost) PlayerExists(charID int) bool {
	return h.w.players[charID] != nil
}

func (h *worldScriptHost) PlayerSnapshot(charID int) (script.PlayerSnapshot, bool) {
	e := h.w.players[charID]
	if e == nil {
		return script.PlayerSnapshot{}, false
	}
	return script.PlayerSnapshot{
		CharID:   e.id,
		Name:     e.name,
		Account:  e.account,
		IsGM:     e.gm,
		Level:    e.char.Level,
		Trans:    e.char.Trans,
		Gold:     e.char.Gold,
		Fame:     e.char.Fame / 100,
		Floor:    e.floor,
		X:        e.x,
		Y:        e.y,
		Dir:      e.dir,
		InBattle: e.fight != nil,
	}, true
}

func (h *worldScriptHost) SysMsg(charID int, text string, color int) {
	e := h.w.players[charID]
	if e == nil || e.client == nil {
		return
	}
	if color < 0 || color >= FontPalCount {
		color = colorWhite
	}
	h.w.sysMsg(e, text, color)
}

func (h *worldScriptHost) Warp(charID, floor, x, y, dir int) bool {
	e := h.w.players[charID]
	if e == nil || e.fight != nil {
		return false
	}
	f := h.w.game.Floors[floor]
	if f == nil || !f.In(x, y) {
		return false
	}
	if dir < 0 || dir > 7 {
		dir = e.dir
	}
	h.w.placeOnFloor(e, floor, x, y, dir)
	h.w.save(e)
	return true
}

func (h *worldScriptHost) Heal(charID int) bool {
	e := h.w.players[charID]
	if e == nil {
		return false
	}
	h.w.healAll(e)
	return true
}

func (h *worldScriptHost) AddGold(charID, delta int) bool {
	e := h.w.players[charID]
	if e == nil {
		return false
	}
	top := int64(maxGold(e.char.Trans))
	sum := int64(e.char.Gold) + int64(delta)
	if sum < 0 {
		return false
	}
	if sum > top {
		sum = top
	}
	e.char.Gold = int(sum)
	h.w.sendInventory(e)
	h.w.saveProgress(e)
	return true
}

func (h *worldScriptHost) AddExp(charID, amount int) int {
	if amount <= 0 {
		return 0
	}
	e := h.w.players[charID]
	if e == nil {
		return 0
	}
	ups := h.w.gainExp(e, amount)
	h.w.sendStatus(e)
	h.w.saveProgress(e)
	return ups
}

func (h *worldScriptHost) AddFame(charID, delta int) bool {
	e := h.w.players[charID]
	if e == nil {
		return false
	}
	scaled := int64(delta) * 100
	if scaled > maxPersonalFame {
		scaled = maxPersonalFame
	} else if scaled < -maxPersonalFame {
		scaled = -maxPersonalFame
	}
	h.w.earnFame(e, int(scaled))
	return true
}

func (h *worldScriptHost) GiveItem(charID, itemID, count int) int {
	if count <= 0 {
		return 0
	}
	e := h.w.players[charID]
	if e == nil {
		return 0
	}
	def := h.w.game.Items[itemID]
	if def == nil {
		return 0
	}
	got := 0
	for ; got < count; got++ {
		if h.w.addItem(e.inv, h.w.newItem(def)) < 0 {
			break
		}
	}
	if got > 0 {
		h.w.itemsChanged(e)
	}
	return got
}

func (h *worldScriptHost) HasItem(charID, itemID, count int) bool {
	if count <= 0 {
		return false
	}
	e := h.w.players[charID]
	if e == nil {
		return false
	}
	return h.w.countItem(e, itemID) >= count
}

func (h *worldScriptHost) TakeItem(charID, itemID, count int) bool {
	if count <= 0 {
		return false
	}
	e := h.w.players[charID]
	if e == nil {
		return false
	}
	return h.w.takeItems(e, []itemNeed{{ID: itemID, N: count}}, false)
}

func (h *worldScriptHost) ConsumeSlot(charID, slot, count int) bool {
	if count <= 0 || slot < data.EquipSlots || slot >= data.ItemSlots {
		return false
	}
	e := h.w.players[charID]
	if e == nil {
		return false
	}
	it := e.inv[slot]
	if it == nil || it.count() < count {
		return false
	}
	if rem := it.count() - count; rem > 0 {
		it.Pile = rem
	} else {
		e.inv[slot] = nil
	}
	h.w.itemsChanged(e)
	return true
}

func (h *worldScriptHost) GivePet(charID, enemyID, level int) bool {
	e := h.w.players[charID]
	if e == nil || h.w.game.Battle == nil {
		return false
	}
	en := h.w.game.Battle.Enemies[enemyID]
	if en == nil || h.w.game.Battle.Temps[en.TempNo] == nil || level > MaxLevel {
		return false
	}
	if level <= 0 {
		level = en.LvMin
	}
	s := battle.EnemySpec{
		Enemy: en,
		Temp:  h.w.game.Battle.Temps[en.TempNo],
		Level: level,
	}
	p := petFromFighter(battle.NewEnemy(s, battle.EnemySlot(0), h.w.game.Battle.Skills, h.w.rnd), e.char.ID)
	if h.w.addPet(e, p) < 0 {
		return false
	}
	h.w.petsChanged(e)
	return true
}

func (h *worldScriptHost) GetCharData(charID int, key string) string {
	return h.w.getScriptKV(fmt.Sprintf("lua:char:%d:%s", charID, key))
}

func (h *worldScriptHost) SetCharData(charID int, key, val string) {
	h.w.setScriptKV(fmt.Sprintf("lua:char:%d:%s", charID, key), val)
}

func (h *worldScriptHost) SendWindow(charID int, spec script.WindowSpec) error {
	p := h.w.players[charID]
	if p == nil || p.client == nil {
		return errors.New("player offline")
	}
	if p.fight != nil || p.trade != nil || p.stall != nil {
		return errors.New("player busy")
	}
	var kind string
	var buttons int
	var text string

	switch spec.Kind {
	case script.WindowAlert:
		kind = "message"
		buttons = BtnOK
		text = strings.Join(wrapWindowLines(spec.Title, 40), "\n")
	case script.WindowConfirm:
		kind = "message"
		buttons = BtnYesNo
		text = strings.Join(wrapWindowLines(spec.Title, 40), "\n")
	case script.WindowInput:
		maxBytes := 40
		kind = "input"
		if spec.Wide {
			kind = "wideinput"
			maxBytes = 58
		}
		buttons = BtnOK | BtnCancel
		text = strings.Join(wrapWindowLines(spec.Title, maxBytes), "\n")
	case script.WindowSelect:
		kind = "select"
		buttons = BtnCancel
		var titleLines []string
		if spec.Title != "" {
			titleLines = wrapWindowLines(spec.Title, 40)
			if len(titleLines) > 7 {
				titleLines = titleLines[:7]
			}
		}
		tCount := len(titleLines)
		maxOpts := 10 - tCount
		lines := make([]string, 0, 1+tCount+min(len(spec.Options), maxOpts))
		lines = append(lines, strconv.Itoa(tCount))
		lines = append(lines, titleLines...)
		for i, opt := range spec.Options {
			if i >= maxOpts {
				break
			}
			clipped := clipWindowLine(opt, 40)
			if clipped == "" {
				clipped = " "
			}
			lines = append(lines, clipped)
		}
		text = strings.Join(lines, "\n")
	default:
		return fmt.Errorf("unsupported window kind %q", spec.Kind)
	}

	h.w.scriptWinSeq++
	if h.w.scriptWinSeq <= 0 {
		h.w.scriptWinSeq = 1
	}
	seq := h.w.scriptWinSeq
	p.window = &npcWindow{
		npc:         spec.NpcID,
		seq:         seq,
		kind:        kind,
		buttons:     buttons,
		scriptToken: spec.Token,
	}
	p.client.Send(&proto.NpcWindow{
		ID:      spec.NpcID,
		Kind:    kind,
		Buttons: buttons,
		Seq:     seq,
		Text:    text,
	})
	return nil
}

func (h *worldScriptHost) StartBattle(charID int, spec script.BattleSpec, onEnd func(result string, survivorIDs []int)) error {
	if h.w.game.Battle == nil {
		return errors.New("battle data not loaded")
	}
	p := h.w.players[charID]
	if p == nil {
		return errors.New("player offline")
	}
	if p.busy() || p.fight != nil {
		return errors.New("player busy")
	}
	if p.isFollower() {
		return errors.New("follower cannot start battle")
	}
	if len(spec.Enemies) == 0 || len(spec.Enemies) > 10 {
		return fmt.Errorf("invalid enemy count %d", len(spec.Enemies))
	}
	fighters := make([]*battle.Fighter, 0, len(spec.Enemies))
	for i, es := range spec.Enemies {
		en := h.w.game.Battle.Enemies[es.ID]
		if en == nil || h.w.game.Battle.Temps[en.TempNo] == nil {
			return fmt.Errorf("unknown enemy %d", es.ID)
		}
		lv := es.Level
		if lv <= 0 {
			lv = en.LvMin
		}
		if lv > MaxLevel {
			lv = MaxLevel
		}
		s := battle.EnemySpec{
			Enemy:    en,
			Temp:     h.w.game.Battle.Temps[en.TempNo],
			Level:    lv,
			DropRate: h.w.Rules.DropRate,
		}
		fighters = append(fighters, battle.NewEnemy(s, battle.EnemySlot(i), h.w.game.Battle.Skills, h.w.rnd))
	}
	var npc *entity
	if spec.NpcID > 0 {
		npc = h.w.floors[p.floor][spec.NpcID]
	}
	p.window = nil
	h.w.startBattleWith(p, fighters, npc, func(result string, members []*entity) {
		if onEnd == nil {
			return
		}
		var ids []int
		for _, m := range members {
			if m != nil {
				ids = append(ids, m.id)
			}
		}
		onEnd(result, ids)
	})
	return nil
}

func (h *worldScriptHost) SpawnNPC(spec script.NpcSpec) (int, error) {
	return h.w.spawnScriptNPC(spec)
}

func (h *worldScriptHost) DespawnNPC(npcID int) {
	h.w.despawnScriptNPC(npcID)
}

func (h *worldScriptHost) MoveNPC(npcID, floor, x, y, dir int) bool {
	return h.w.moveScriptNPC(npcID, floor, x, y, dir)
}

func (h *worldScriptHost) StepNPC(npcID, dir int) bool {
	return h.w.stepScriptNPC(npcID, dir)
}

func (h *worldScriptHost) TurnNPC(npcID, dir int) bool {
	return h.w.turnScriptNPC(npcID, dir)
}

func (h *worldScriptHost) RoamNPC(npcID, anchorX, anchorY, radius int) bool {
	return h.w.roamScriptNPC(npcID, anchorX, anchorY, radius)
}

func (h *worldScriptHost) NpcSay(npcID int, text string) {
	h.w.sayScriptNPC(npcID, text)
}

func (h *worldScriptHost) NpcPos(npcID int) (script.NpcPos, bool) {
	return h.w.npcPosScript(npcID)
}

func (h *worldScriptHost) NpcInBattle(npcID int) bool {
	return h.w.npcInBattleScript(npcID)
}

func (h *worldScriptHost) GetKV(key string) string {
	return h.w.getScriptKV("lua:kv:" + key)
}

func (h *worldScriptHost) SetKV(key, val string) {
	h.w.setScriptKV("lua:kv:"+key, val)
}

func (w *World) getScriptKV(fullKey string) string {
	if w.scriptKV == nil {
		w.scriptKV = map[string]string{}
	}
	if v, ok := w.scriptKV[fullKey]; ok {
		return v
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	v, err := w.db.GetKV(ctx, fullKey)
	if err != nil {
		w.log.Warn("读取 Lua KV 失败", "key", fullKey, "err", err)
		return ""
	}
	w.scriptKV[fullKey] = v
	return v
}

func (w *World) setScriptKV(fullKey, val string) {
	if w.scriptKV == nil {
		w.scriptKV = map[string]string{}
	}
	w.scriptKV[fullKey] = val
	w.enqueue("luakv:"+fullKey, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := w.db.PutKV(ctx, fullKey, val); err != nil {
			w.log.Error("保存 Lua KV 失败", "key", fullKey, "err", err)
		}
	})
}

func scriptWindowReply(win *npcWindow, button int, data string) script.WindowReply {
	reply := script.WindowReply{
		Button: button,
		Data:   data,
	}
	switch win.kind {
	case "select":
		if button&BtnCancel != 0 || strings.TrimSpace(data) == "" {
			reply.Canceled = true
			return reply
		}
		choice, err := strconv.Atoi(strings.TrimSpace(data))
		if err != nil || choice <= 0 {
			reply.Canceled = true
			return reply
		}
		reply.Choice = choice
	case "input", "wideinput":
		if button&BtnCancel != 0 || button&BtnOK == 0 {
			reply.Canceled = true
		}
	default:
		if button&(BtnCancel|BtnNo) != 0 || (win.buttons&BtnYes != 0 && button&BtnYes == 0) || (win.buttons&BtnOK != 0 && button&BtnOK == 0) {
			reply.Canceled = true
		}
	}
	return reply
}

func halfWidth(r rune) int {
	if r > 0xff {
		return 2
	}
	return 1
}

func wrapWindowLines(text string, maxBytes int) []string {
	if maxBytes <= 0 {
		return nil
	}
	var out []string
	for _, para := range strings.Split(text, "\n") {
		var line strings.Builder
		w := 0
		for _, r := range para {
			if r == '\r' {
				continue
			}
			cw := halfWidth(r)
			if w+cw > maxBytes && line.Len() > 0 {
				out = append(out, line.String())
				line.Reset()
				w = 0
			}
			line.WriteRune(r)
			w += cw
		}
		out = append(out, line.String())
	}
	return out
}

func clipWindowLine(text string, maxBytes int) string {
	var b strings.Builder
	w := 0
	for _, r := range text {
		if r == '\n' || r == '\r' {
			r = ' '
		}
		cw := halfWidth(r)
		if w+cw > maxBytes {
			break
		}
		b.WriteRune(r)
		w += cw
	}
	return b.String()
}

// tryPublicScriptCommand dispatches top-level /<cmd> [args] in Chat ONLY for public
// script commands explicitly registered with gm_only = false (e.g. /quiz, /quiz stats).
// GM-only commands and /lua remain completely invisible and inaccessible to non-GM players.
func (w *World) tryPublicScriptCommand(e *entity, text string) bool {
	if w.scripts == nil || !strings.HasPrefix(text, "/") {
		return false
	}
	subcmd, args := splitLuaCommand(text[1:])
	if subcmd == "" {
		return false
	}
	isPublic := false
	for _, c := range w.scripts.Commands(false) {
		if c.Name == subcmd {
			isPublic = true
			break
		}
	}
	if !isPublic {
		return false
	}
	handled, errMsg := w.scripts.OnCommand(e.id, e.gm, subcmd, args)
	if errMsg != "" {
		w.sysMsg(e, errMsg, colorRed)
		return true
	}
	return handled
}

func (w *World) sendLuaCommandHelp(e *entity) {
	cmds := w.scripts.Commands(e.gm)
	if len(cmds) == 0 {
		w.sysMsg(e, "没有可用的 /lua 子命令。", colorYellow)
		return
	}
	names := make([]string, 0, len(cmds))
	for _, c := range cmds {
		if c.Desc != "" {
			names = append(names, c.Name+"("+c.Desc+")")
		} else {
			names = append(names, c.Name)
		}
	}
	w.sysMsg(e, "用法：/lua <子命令>；可用："+strings.Join(names, "，"), colorYellow)
}

func splitLuaCommand(rest string) (subcmd, args string) {
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return "", ""
	}
	if i := strings.IndexAny(rest, " \t"); i >= 0 {
		return rest[:i], strings.TrimSpace(rest[i+1:])
	}
	return rest, ""
}
