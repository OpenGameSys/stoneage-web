package world

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/script"
)

type mockScriptEngine struct {
	reloadStats script.ReloadStats
	reloadErr   error
	reloads     int
	closed      bool
	ticks       int

	logins     []int
	logouts    []int
	onLogoutFn func(charID int)
	npcTalks   [][2]int
	itemHooks  map[int]bool
	itemUses   [][4]int
	itemRet    bool
	battleEnds []struct {
		charID int
		result string
		npcID  int
	}
	levelUps []struct {
		charID int
		oldLv  int
		newLv  int
	}
	winReplies []struct {
		charID int
		token  uint64
		reply  script.WindowReply
	}
	cmds []struct {
		charID int
		isGM   bool
		subcmd string
		args   string
	}
	cmdHandled bool
	cmdErr     string
	cmdList    []script.CommandInfo
}

func (m *mockScriptEngine) Load() error { return nil }
func (m *mockScriptEngine) Reload() (script.ReloadStats, error) {
	m.reloads++
	return m.reloadStats, m.reloadErr
}
func (m *mockScriptEngine) Close()                   { m.closed = true }
func (m *mockScriptEngine) ActiveCounts() (int, int) { return 0, 0 }
func (m *mockScriptEngine) Tick(time.Time)           { m.ticks++ }
func (m *mockScriptEngine) OnLogin(charID int)       { m.logins = append(m.logins, charID) }
func (m *mockScriptEngine) OnLogout(charID int) {
	m.logouts = append(m.logouts, charID)
	if m.onLogoutFn != nil {
		m.onLogoutFn(charID)
	}
}
func (m *mockScriptEngine) OnNpcTalk(charID, npcID int) {
	m.npcTalks = append(m.npcTalks, [2]int{charID, npcID})
}
func (m *mockScriptEngine) HasItemHook(itemID int) bool { return m.itemHooks[itemID] }
func (m *mockScriptEngine) OnItemUse(c, s, id, tgt int) bool {
	m.itemUses = append(m.itemUses, [4]int{c, s, id, tgt})
	return m.itemRet
}
func (m *mockScriptEngine) OnBattleEnd(c int, r string, npc int) {
	m.battleEnds = append(m.battleEnds, struct {
		charID int
		result string
		npcID  int
	}{c, r, npc})
}
func (m *mockScriptEngine) OnLevelUp(c, oldLv, newLv int) {
	m.levelUps = append(m.levelUps, struct{ charID, oldLv, newLv int }{c, oldLv, newLv})
}
func (m *mockScriptEngine) OnWindowReply(c int, tok uint64, r script.WindowReply) {
	m.winReplies = append(m.winReplies, struct {
		charID int
		token  uint64
		reply  script.WindowReply
	}{c, tok, r})
}
func (m *mockScriptEngine) OnCommand(c int, gm bool, sub, args string) (bool, string) {
	m.cmds = append(m.cmds, struct {
		charID       int
		isGM         bool
		subcmd, args string
	}{c, gm, sub, args})
	return m.cmdHandled, m.cmdErr
}
func (m *mockScriptEngine) Commands(bool) []script.CommandInfo { return m.cmdList }

func TestScriptNPCLifecycleAndValidation(t *testing.T) {
	w, db, g := setup(t)
	// Verified Samugiru outdoor floor 1000 plaza tile (75, 92) and warp tile (106, 91).
	if g.Floors[1000] == nil {
		t.Fatal("missing floor 1000")
	}

	c := newChar(t, db, "npcviewer", 1000, 76, 92)
	cl := &fakeClient{}
	w.Enter(c, cl)
	cl.take()

	var npcID int
	w.Do(func() {
		// Invalid floor
		if _, err := w.spawnScriptNPC(script.NpcSpec{Name: "bad", Sprite: 16017, Floor: 999999, X: 1, Y: 1}); err == nil {
			t.Error("expected error for invalid floor")
		}
		// Out of bounds
		if _, err := w.spawnScriptNPC(script.NpcSpec{Name: "bad", Sprite: 16017, Floor: 1000, X: -1, Y: 92}); err == nil {
			t.Error("expected error for out-of-bounds")
		}
		// Warp tile
		if _, err := w.spawnScriptNPC(script.NpcSpec{Name: "bad", Sprite: 16017, Floor: 1000, X: 106, Y: 91}); err == nil {
			t.Error("expected error for warp tile")
		}
		// Valid spawn at (75, 92)
		var err error
		npcID, err = w.spawnScriptNPC(script.NpcSpec{Name: "测试使者", Sprite: 16017, Floor: 1000, X: 75, Y: 92, Dir: 2})
		if err != nil {
			t.Fatalf("spawn failed: %v", err)
		}
		if npcID < scriptNpcIDBase {
			t.Fatalf("npcID %d < %d", npcID, scriptNpcIDBase)
		}
		// Overlapping spawn at same (75, 92) must succeed (for Reload overlap).
		npcID2, err := w.spawnScriptNPC(script.NpcSpec{Name: "新使者", Sprite: 16017, Floor: 1000, X: 75, Y: 92, Dir: 0})
		if err != nil {
			t.Fatalf("overlapping spawn should succeed: %v", err)
		}
		if npcID2 <= npcID {
			t.Fatalf("expected monotonic IDs: %d <= %d", npcID2, npcID)
		}
		w.despawnScriptNPC(npcID2)
	})

	if ap, ok := find[*proto.ObjAppear](cl.take()); !ok || len(ap.Objs) == 0 || ap.Objs[0].ID != npcID {
		t.Fatalf("viewer should see ObjAppear for dynamic NPC")
	}

	w.Do(func() {
		w.sayScriptNPC(npcID, "欢迎来到萨姆吉尔！")
	})
	if tk, ok := find[*proto.NpcTalk](cl.take()); !ok || tk.ID != npcID || tk.Window || tk.Text != "欢迎来到萨姆吉尔！" {
		t.Fatalf("unexpected NpcTalk: %+v", tk)
	}

	w.Do(func() {
		if !w.moveScriptNPC(npcID, 1000, 78, 92, 4) {
			t.Fatal("moveScriptNPC failed")
		}
		pos, ok := w.npcPosScript(npcID)
		if !ok || pos.Floor != 1000 || pos.X != 78 || pos.Y != 92 || pos.Dir != 4 {
			t.Fatalf("unexpected pos: %+v ok=%v", pos, ok)
		}
		// FindFreeTile should avoid occupied (78, 92) and (76, 92)
		fx, fy, ok := w.findFreeScriptTile(1000, 78, 92, 3)
		if !ok || (fx == 78 && fy == 92) || (fx == 76 && fy == 92) {
			t.Fatalf("findFreeScriptTile returned occupied tile (%d,%d) ok=%v", fx, fy, ok)
		}
	})
	if mv, ok := find[*proto.ObjMove](cl.take()); !ok || mv.ID != npcID || mv.X != 78 || mv.Y != 92 || mv.Dir != 4 {
		t.Fatalf("viewer should see ObjMove: %+v", mv)
	}

	// Open a script window bound to npcID, then despawn npcID -> window must clear & ObjDisappear sent.
	w.Do(func() {
		host := &worldScriptHost{w: w}
		if err := host.SendWindow(int(c.ID), script.WindowSpec{Kind: script.WindowAlert, Title: "hi", NpcID: npcID, Token: 42}); err != nil {
			t.Fatal(err)
		}
		w.despawnScriptNPC(npcID)
		if w.players[int(c.ID)].window != nil {
			t.Fatal("despawnScriptNPC should clear player window")
		}
		if _, ok := w.npcPosScript(npcID); ok {
			t.Fatal("despawned NPC should not report position")
		}
	})
	if dis, ok := find[*proto.ObjDisappear](cl.take()); !ok || len(dis.IDs) == 0 {
		t.Fatalf("viewer should see ObjDisappear")
	}
}

func TestWorldScriptHostAndHooks(t *testing.T) {
	w, db, _ := setup(t)
	eng := &mockScriptEngine{
		itemHooks:  map[int]bool{1234: true},
		itemRet:    true,
		cmdHandled: true,
		cmdList:    []script.CommandInfo{{Name: "quiz", Desc: "答题"}},
	}
	w.Do(func() { w.scripts = eng })

	c := newChar(t, db, "hero", 1000, 75, 92)
	cl := &gmClient{account: "hero"}
	w.Enter(c, cl)
	cl.take()
	id := int(c.ID)

	if len(eng.logins) != 1 || eng.logins[0] != id {
		t.Fatalf("OnLogin not called: %v", eng.logins)
	}

	// Test Host player mutations & KV
	host := &worldScriptHost{w: w}
	w.Do(func() {
		if !host.AddGold(id, 500) || host.AddGold(id, -600) {
			t.Fatal("AddGold bounds failed")
		}
		snap, ok := host.PlayerSnapshot(id)
		if !ok || snap.Gold != 500 {
			t.Fatalf("unexpected gold snapshot: %+v", snap)
		}
		if !host.AddFame(id, 12) {
			t.Fatal("AddFame failed")
		}
		snap, _ = host.PlayerSnapshot(id)
		if snap.Fame != 12 {
			t.Fatalf("expected displayed fame 12, got %d", snap.Fame)
		}
		if got := host.GiveItem(id, 1234, 2); got != 2 {
			t.Fatalf("GiveItem got %d", got)
		}
		if !host.HasItem(id, 1234, 2) || host.HasItem(id, 1234, 3) {
			t.Fatal("HasItem count mismatch")
		}
		// GivePet
		if !host.GivePet(id, 9, 5) {
			t.Fatal("GivePet failed")
		}
		if host.GivePet(id, 999999, 1) {
			t.Fatal("invalid GivePet should fail")
		}
		// KV + CharData
		host.SetKV("round", "3")
		host.SetCharData(id, "score", "99")
		if host.GetKV("round") != "3" || host.GetCharData(id, "score") != "99" {
			t.Fatal("KV cache read mismatch")
		}
		// GainExp triggers OnLevelUp
		ups := host.AddExp(id, 100000)
		if ups <= 0 || len(eng.levelUps) == 0 {
			t.Fatalf("expected level up hook: ups=%d levelUps=%+v", ups, eng.levelUps)
		}
	})

	// Test Flush persists lua KV to SQLite
	if !w.Flush(3 * time.Second) {
		t.Fatal("Flush timeout")
	}
	v, err := db.GetKV(context.Background(), "lua:kv:round")
	if err != nil || v != "3" {
		t.Fatalf("persisted lua:kv:round = %q, err=%v", v, err)
	}
	cv, err := db.GetKV(context.Background(), fmt.Sprintf("lua:char:%d:score", id))
	if err != nil || cv != "99" {
		t.Fatalf("persisted lua:char:%d:score = %q, err=%v", id, cv, err)
	}
	// Verify with Sprintf key via fresh cache miss
	w.Do(func() {
		delete(w.scriptKV, "lua:kv:round")
		if host.GetKV("round") != "3" {
			t.Fatal("expected GetKV to load persisted value from DB")
		}
	})

	// Test ItemUse hook intercepts item 1234 without consuming it
	w.ItemUse(id, data.EquipSlots, 0)
	if len(eng.itemUses) != 1 || eng.itemUses[0][2] != 1234 {
		t.Fatalf("OnItemUse not invoked: %+v", eng.itemUses)
	}
	w.Do(func() {
		if !host.HasItem(id, 1234, 2) {
			t.Fatal("hooked ItemUse should not consume item when returning true")
		}
		// ConsumeSlot
		if !host.ConsumeSlot(id, data.EquipSlots, 1) || !host.HasItem(id, 1234, 1) {
			t.Fatal("ConsumeSlot failed")
		}
		if !host.TakeItem(id, 1234, 1) || host.HasItem(id, 1234, 1) {
			t.Fatal("TakeItem failed")
		}
	})

	// Test WindowSelect wrapping (long title > 40 half-width bytes, T <= 7, T + opts <= 10)
	var winSeq int
	w.Do(func() {
		longTitle := strings.Repeat("A", 45) + "\n" + strings.Repeat("测", 25)
		opts := make([]string, 12)
		for i := range opts {
			opts[i] = strings.Repeat("选", 25)
		}
		if err := host.SendWindow(id, script.WindowSpec{
			Kind:    script.WindowSelect,
			Title:   longTitle,
			Options: opts,
			Token:   777,
		}); err != nil {
			t.Fatal(err)
		}
	})
	nw, ok := find[*proto.NpcWindow](cl.take())
	if !ok || nw.Kind != "select" {
		t.Fatalf("expected select NpcWindow, got %+v", nw)
	}
	winSeq = nw.Seq
	lines := strings.Split(nw.Text, "\n")
	if len(lines) != 11 { // "1" line count + 10 body lines (T + options <= 10)
		t.Fatalf("expected 1+10 lines, got %d: %q", len(lines), nw.Text)
	}
	// Reply with option 2
	w.NpcWindowReply(id, 0, winSeq, 0, "2")
	if len(eng.winReplies) != 1 || eng.winReplies[0].token != 777 || eng.winReplies[0].reply.Choice != 2 || eng.winReplies[0].reply.Canceled {
		t.Fatalf("unexpected window reply: %+v", eng.winReplies)
	}

	// Test crafted button == 0 on BtnYesNo ("message") window sets Canceled: true
	w.Do(func() {
		if err := host.SendWindow(id, script.WindowSpec{
			Kind:  script.WindowConfirm,
			Title: "确认继续？",
			Token: 778,
		}); err != nil {
			t.Fatal(err)
		}
	})
	cw, ok := find[*proto.NpcWindow](cl.take())
	if !ok || cw.Kind != "message" || cw.Buttons != BtnYesNo {
		t.Fatalf("expected confirm NpcWindow, got %+v", cw)
	}
	w.NpcWindowReply(id, 0, cw.Seq, 0, "")
	if len(eng.winReplies) != 2 || eng.winReplies[1].token != 778 || !eng.winReplies[1].reply.Canceled {
		t.Fatalf("button == 0 on BtnYesNo window should set Canceled=true, got %+v", eng.winReplies)
	}
	if r := scriptWindowReply(&npcWindow{kind: "message", buttons: BtnYesNo}, BtnYes, ""); r.Canceled {
		t.Fatalf("BtnYes on BtnYesNo should not be canceled: %+v", r)
	}
	if r := scriptWindowReply(&npcWindow{kind: "message", buttons: BtnYesNo}, BtnNo, ""); !r.Canceled {
		t.Fatalf("BtnNo on BtnYesNo should be canceled: %+v", r)
	}
	if r := scriptWindowReply(&npcWindow{kind: "message", buttons: BtnOK}, 0, ""); !r.Canceled {
		t.Fatalf("button == 0 on BtnOK should be canceled: %+v", r)
	}
	if r := scriptWindowReply(&npcWindow{kind: "message", buttons: BtnOK}, BtnOK, ""); r.Canceled {
		t.Fatalf("BtnOK on BtnOK should not be canceled: %+v", r)
	}

	// Non-GM /lua must NOT reach script engine; public /quiz works for non-GM and respects muteUntil.
	w.Chat(id, "near", "/lua", 0, 3)
	w.Chat(id, "near", "/lua quiz arg1", 0, 3)
	if len(eng.cmds) != 0 {
		t.Fatalf("non-GM /lua must not reach script engine, got %+v", eng.cmds)
	}
	w.Chat(id, "near", "/quiz arg1", 0, 3)
	if len(eng.cmds) != 1 || eng.cmds[0].subcmd != "quiz" || eng.cmds[0].args != "arg1" {
		t.Fatalf("unexpected /quiz command capture: %+v", eng.cmds)
	}
	w.Do(func() {
		w.players[id].gm = true
		w.players[id].muteUntil = time.Now().Add(5 * time.Minute)
	})
	w.Chat(id, "near", "/quiz muted", 0, 3)
	if len(eng.cmds) != 1 {
		t.Fatalf("muted player /quiz in chat should be blocked: %+v", eng.cmds)
	}
	w.GmCommand(id, "/reloadlua")
	if eng.reloads != 1 {
		t.Fatalf("expected 1 reload, got %d", eng.reloads)
	}

	// Test StartBattle + escape invokes onEnd at most once, and OnLogout fires while player is still queryable
	var endCalls int
	var endRes string
	var logoutSnapOK bool
	var logoutExists bool
	var logoutSnap script.PlayerSnapshot
	eng.onLogoutFn = func(charID int) {
		logoutExists = host.PlayerExists(charID)
		logoutSnap, logoutSnapOK = host.PlayerSnapshot(charID)
		host.SetCharData(charID, "logout_seen", "yes")
		host.Warp(charID, 1000, 77, 92, 2)
	}
	w.Do(func() {
		if err := host.StartBattle(id, script.BattleSpec{
			Enemies: []script.EnemySpec{{ID: 9, Level: 1}},
		}, func(result string, survivorIDs []int) {
			endCalls++
			endRes = result
		}); err != nil {
			t.Fatalf("StartBattle failed: %v", err)
		}
		// Simulate disconnect during battle -> abandonBattle triggers finishRoomEscape once
		w.leave(w.players[id])
	})
	if endCalls != 1 || endRes != "escape" {
		t.Fatalf("expected 1 escape onEnd call, got calls=%d res=%q", endCalls, endRes)
	}
	if len(eng.logouts) != 1 || eng.logouts[0] != id {
		t.Fatalf("OnLogout not called: %v", eng.logouts)
	}
	if !logoutExists || !logoutSnapOK || logoutSnap.CharID != id || logoutSnap.Name != "hero" {
		t.Fatalf("OnLogout should fire while player exists and snapshot is valid: exists=%v ok=%v snap=%+v", logoutExists, logoutSnapOK, logoutSnap)
	}
	w.Do(func() {
		if host.PlayerExists(id) {
			t.Fatal("player should be removed after leave")
		}
		if _, ok := host.PlayerSnapshot(id); ok {
			t.Fatal("PlayerSnapshot should return false after leave")
		}
		if w.floors[1000][id] != nil {
			t.Fatal("player warped in OnLogout should still be removed from floor after leave")
		}
	})
	if !w.Flush(3 * time.Second) {
		t.Fatal("Flush timeout after leave")
	}
	lv, err := db.GetKV(context.Background(), fmt.Sprintf("lua:char:%d:logout_seen", id))
	if err != nil || lv != "yes" {
		t.Fatalf("persisted lua:char:%d:logout_seen = %q, err=%v", id, lv, err)
	}
}

func TestScriptNPCCollisionAndPatrol(t *testing.T) {
	w, db, g := setup(t)
	f1000 := g.Floors[1000]
	if f1000 == nil {
		t.Fatal("missing floor 1000")
	}

	viewerChar := newChar(t, db, "patrolviewer", 1000, 84, 89)
	viewerCl := &fakeClient{}
	w.Enter(viewerChar, viewerCl)
	viewerID := int(viewerChar.ID)
	viewerCl.take()

	w.Do(func() {
		// 1. Multi-tile building footprint check:
		// Object 10203 at (44,52) on floor 1000 has size 3x2 (covers 44..46, 51..52);
		// cell (45,51) has Tiles.Walkable == true in raw LS2MAP, but falls inside 10203's footprint.
		if !g.Tiles.Walkable(f1000, 45, 51) {
			t.Fatal("precondition: expected raw Tiles.Walkable(1000, 45, 51) == true")
		}
		if !w.isBuildingFootprint(f1000, 45, 51) {
			t.Fatal("expected (45,51) to be marked inside multi-tile building footprint")
		}
		if _, err := w.spawnScriptNPC(script.NpcSpec{Name: "穿房怪", Sprite: 100250, Floor: 1000, X: 45, Y: 51}); err == nil {
			t.Fatal("spawnScriptNPC must reject tile inside multi-tile building footprint")
		}

		// 2. Diagonal corner-cutting prevention:
		// On floor 1000, (87,89) has unwalkable object 11025, while (86,89), (86,88), and (87,88) are walkable.
		// Stepping diagonally dir=4 (+1,-1) from (86,89) -> (87,88) would slice through obstacle (87,89).
		cornerID, err := w.spawnScriptNPC(script.NpcSpec{Name: "角落怪", Sprite: 100250, Floor: 1000, X: 86, Y: 89, Dir: 4})
		if err != nil {
			t.Fatalf("spawn at (86,89) failed: %v", err)
		}
		if w.stepScriptNPC(cornerID, 4) {
			t.Fatal("stepScriptNPC must reject diagonal corner-cutting past obstacle (87,89)")
		}
		// Orthogonal dir=3 (0,-1) to (86,88) is clear and must succeed.
		if !w.stepScriptNPC(cornerID, 3) {
			t.Fatal("expected orthogonal step dir=3 from (86,89) to (86,88) to succeed")
		}
		w.despawnScriptNPC(cornerID)

		// 3. Warp 1-tile doorway buffer check:
		// (106,91) is a warp on floor 1000; stepping onto (105,91) (1 tile from warp) must be rejected.
		doorID, err := w.spawnScriptNPC(script.NpcSpec{Name: "门口怪", Sprite: 100250, Floor: 1000, X: 104, Y: 91, Dir: 5})
		if err != nil {
			t.Fatalf("spawn at (104,91) failed: %v", err)
		}
		if w.stepScriptNPC(doorID, 5) {
			t.Fatal("stepScriptNPC must not step into 1-tile doorway buffer next to warp (106,91)")
		}
		w.despawnScriptNPC(doorID)

		// 4. Entity occupancy & busy-state pause + bounded roaming:
		// viewer is at (84,89); spawn monster adjacent at (83,89).
		roamID, err := w.spawnScriptNPC(script.NpcSpec{Name: "巡逻怪", Sprite: 100250, Floor: 1000, X: 83, Y: 89, Dir: 5})
		if err != nil {
			t.Fatalf("spawn at (83,89) failed: %v", err)
		}
		if w.stepScriptNPC(roamID, 5) {
			t.Fatal("stepScriptNPC must reject stepping onto occupied player tile (84,89)")
		}

		// Open dialog window bound to roamID -> roam/step/turn must pause while dialog is open.
		host := &worldScriptHost{w: w}
		if err := host.SendWindow(viewerID, script.WindowSpec{Kind: script.WindowAlert, Title: "挑战", NpcID: roamID, Token: 99}); err != nil {
			t.Fatalf("SendWindow: %v", err)
		}
		if w.roamScriptNPC(roamID, -1, -1, 3) || w.turnScriptNPC(roamID, 2) {
			t.Fatal("NPC with open player dialog window must pause roaming and turning")
		}
		w.players[viewerID].window = nil

		// 30 patrol steps must stay strictly within radius 3 of spawn anchor (83,89) and valid open tiles.
		movedCount := 0
		for i := 0; i < 30; i++ {
			if w.roamScriptNPC(roamID, -1, -1, 3) {
				movedCount++
			}
			pos, ok := w.npcPosScript(roamID)
			if !ok {
				t.Fatal("roamID disappeared")
			}
			if max(abs(pos.X-83), abs(pos.Y-89)) > 3 {
				t.Fatalf("roam exceeded radius 3 from (83,89): got (%d,%d)", pos.X, pos.Y)
			}
			if !w.isTerrainOpenForScript(f1000, pos.X, pos.Y) || w.nearWarp(1000, pos.X, pos.Y, 1) {
				t.Fatalf("roamed onto invalid/blocked tile (%d,%d)", pos.X, pos.Y)
			}
			if pos.X == 84 && pos.Y == 89 {
				t.Fatal("roamed onto occupied viewer tile (84,89)")
			}
		}
		if movedCount == 0 {
			t.Fatal("expected roamScriptNPC to move at least once in open plaza")
		}
	})

	if _, ok := find[*proto.ObjMove](viewerCl.take()); !ok {
		t.Fatal("expected viewer to receive ObjMove packets during patrol steps")
	}
}
