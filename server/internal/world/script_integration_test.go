package world

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/script"
	"sa/server/internal/store"
)

func setupWithScripts(t *testing.T) (*World, store.Store, *data.Game) {
	t.Helper()
	const gamedataDir = "../../../gamedata"
	if _, err := os.Stat(gamedataDir); err != nil {
		t.Skip("没有原版数据")
	}
	scriptsDir := filepath.Join("..", "..", "..", "scripts")
	if _, err := os.Stat(filepath.Join(scriptsDir, "init.lua")); err != nil {
		t.Fatalf("missing Lua scripts directory: %v", err)
	}
	gameOnce.Do(func() { gameOnce.g, gameOnce.err = data.Load(gamedataDir) })
	if gameOnce.err != nil {
		t.Fatal(gameOnce.err)
	}
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "w.db"))
	if err != nil {
		t.Fatal(err)
	}
	w := New(gameOnce.g, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
	w.Name = "测试一线"
	if err := w.EnableScripts(script.Config{ScriptsDir: scriptsDir}); err != nil {
		db.Close()
		t.Fatalf("EnableScripts failed: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		w.Run(ctx)
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
		db.Close()
	})
	return w, db, gameOnce.g
}

type scriptNPCInfo struct {
	id    int
	name  string
	floor int
	x, y  int
}

func findScriptNPCByName(w *World, floor int, name string) (scriptNPCInfo, bool) {
	var out scriptNPCInfo
	var found bool
	w.Do(func() {
		for id, n := range w.scriptNPCs {
			if n.floor == floor && n.name == name {
				out = scriptNPCInfo{id: id, name: n.name, floor: n.floor, x: n.x, y: n.y}
				found = true
				return
			}
		}
	})
	return out, found
}

func listSiegeNPCs(w *World, floor int) []scriptNPCInfo {
	var list []scriptNPCInfo
	w.Do(func() {
		for id, n := range w.scriptNPCs {
			if n.floor == floor && n.name != "猜题考官" && n.name != "活动使者" {
				list = append(list, scriptNPCInfo{id: id, name: n.name, floor: n.floor, x: n.x, y: n.y})
			}
		}
	})
	sort.Slice(list, func(i, j int) bool { return list[i].id < list[j].id })
	return list
}

func adjacentWalkable(g *data.Game, floor, x, y int) (int, int, bool) {
	f := g.Floors[floor]
	if f == nil {
		return 0, 0, false
	}
	for d := 0; d < 8; d++ {
		tx, ty := x+MOVE[d][0], y+MOVE[d][1]
		if g.Tiles.Walkable(f, tx, ty) {
			if _, warp := g.WarpAt(floor, tx, ty); !warp {
				return tx, ty, true
			}
		}
	}
	if g.Tiles.Walkable(f, x, y) {
		return x, y, true
	}
	return 0, 0, false
}

func collectMsgs[T proto.Message](msgs []proto.Message) []T {
	var out []T
	for _, m := range msgs {
		if v, ok := m.(T); ok {
			out = append(out, v)
		}
	}
	return out
}

func quizStage1Answer(text string) int {
	switch {
	case strings.Contains(text, "萨姆吉尔村的村外"):
		return 1
	case strings.Contains(text, "基础货币名称"):
		return 2
	case strings.Contains(text, "恢复体力应去哪里"):
		return 1
	case strings.Contains(text, "记录复活位置的设施"):
		return 2
	default:
		return 0
	}
}

var (
	reAddExpr = regexp.MustCompile(`(\d+)\s*\*\s*(\d+)\s*\+\s*(\d+)`)
	reSubExpr = regexp.MustCompile(`(\d+)\s*\*\s*(\d+)\s*-\s*(\d+)`)
)

func evalQuizMath(text string) (int, bool) {
	if m := reAddExpr.FindStringSubmatch(text); len(m) == 4 {
		a, _ := strconv.Atoi(m[1])
		b, _ := strconv.Atoi(m[2])
		c, _ := strconv.Atoi(m[3])
		return a*b + c, true
	}
	if m := reSubExpr.FindStringSubmatch(text); len(m) == 4 {
		a, _ := strconv.Atoi(m[1])
		b, _ := strconv.Atoi(m[2])
		c, _ := strconv.Atoi(m[3])
		return a*b - c, true
	}
	return 0, false
}

func TestScriptQuizFlow(t *testing.T) {
	w, db, _ := setupWithScripts(t)
	w.GMs = map[string]bool{"quizgm": true}

	gmChar := newChar(t, db, "quizgm", 1000, 76, 92)
	gmCl := &gmClient{account: "quizgm"}
	w.Enter(gmChar, gmCl)
	gmCl.take()

	plChar := newChar(t, db, "quizplayer", 1000, 77, 92)
	cl := &gmClient{account: "quizplayer"}
	w.Enter(plChar, cl)
	pid := int(plChar.ID)
	cl.take()

	// Non-GM player sending /lua or /lua quiz or /siege must NOT open script windows or leak /lua help.
	probeChar := newChar(t, db, "luaprobe", 1000, 78, 92)
	probeCl := &gmClient{account: "luaprobe"}
	w.Enter(probeChar, probeCl)
	probeID := int(probeChar.ID)
	probeCl.take()
	w.Chat(probeID, "near", "/lua", 0, 3)
	w.Chat(probeID, "near", "/lua quiz", 0, 3)
	w.Chat(probeID, "near", "/siege status", 0, 3)
	for _, m := range probeCl.take() {
		if _, isWin := m.(*proto.NpcWindow); isWin {
			t.Fatalf("non-GM /lua or /siege should not open NpcWindow: %+v", m)
		}
		if cm, ok := m.(*proto.ChatMsg); ok && strings.Contains(cm.Text, "用法：/lua") {
			t.Fatalf("non-GM /lua leaked GM script command help: %+v", cm)
		}
	}
	cl.take()
	gmCl.take()

	// Round 1: Non-GM player sends /quiz via Chat and takes base reward (BtnNo on Stage 3).
	w.Chat(pid, "near", "/quiz", 0, 3)
	w1, ok := find[*proto.NpcWindow](cl.take())
	if !ok || w1.Kind != "select" {
		t.Fatalf("expected select NpcWindow for Stage 1, got %+v (ok=%v)", w1, ok)
	}
	ans1 := quizStage1Answer(w1.Text)
	if ans1 == 0 {
		t.Fatalf("unrecognized Stage 1 question: %q", w1.Text)
	}
	w.NpcWindowReply(pid, w1.ID, w1.Seq, 0, strconv.Itoa(ans1))

	w2, ok := find[*proto.NpcWindow](cl.take())
	if !ok || w2.Kind != "input" {
		t.Fatalf("expected input NpcWindow for Stage 2, got %+v (ok=%v)", w2, ok)
	}
	ans2, ok := evalQuizMath(w2.Text)
	if !ok {
		t.Fatalf("failed to parse Stage 2 math expression: %q", w2.Text)
	}
	w.NpcWindowReply(pid, w2.ID, w2.Seq, BtnOK, strconv.Itoa(ans2))

	w3, ok := find[*proto.NpcWindow](cl.take())
	if !ok || w3.Kind != "message" || w3.Buttons != BtnYesNo {
		t.Fatalf("expected confirm NpcWindow for Stage 3, got %+v (ok=%v)", w3, ok)
	}
	w.NpcWindowReply(pid, w3.ID, w3.Seq, BtnNo, "")
	msgs := cl.take()
	alert1, ok := find[*proto.NpcWindow](msgs)
	if !ok || alert1.Buttons != BtnOK || !strings.Contains(alert1.Text, "恭喜通关") {
		t.Fatalf("expected base reward alert after BtnNo, got %s", fmtMsgs(msgs))
	}
	w.NpcWindowReply(pid, alert1.ID, alert1.Seq, BtnOK, "")
	cl.take()

	// Round 2: Answer Stage 3 bonus challenge (BtnYes -> solve ba * bb - bc) for double reward + item 24147.
	w.Chat(pid, "near", "/quiz", 0, 3)
	w1b, ok := find[*proto.NpcWindow](cl.take())
	if !ok || w1b.Kind != "select" {
		t.Fatalf("expected select NpcWindow for Round 2 Stage 1, got %+v", w1b)
	}
	ans1b := quizStage1Answer(w1b.Text)
	if ans1b == 0 {
		t.Fatalf("unrecognized Round 2 Stage 1 question: %q", w1b.Text)
	}
	w.NpcWindowReply(pid, w1b.ID, w1b.Seq, 0, strconv.Itoa(ans1b))

	w2b, ok := find[*proto.NpcWindow](cl.take())
	if !ok || w2b.Kind != "input" {
		t.Fatalf("expected input NpcWindow for Round 2 Stage 2, got %+v", w2b)
	}
	ans2b, ok := evalQuizMath(w2b.Text)
	if !ok {
		t.Fatalf("failed to parse Round 2 Stage 2 math: %q", w2b.Text)
	}
	w.NpcWindowReply(pid, w2b.ID, w2b.Seq, BtnOK, strconv.Itoa(ans2b))

	w3b, ok := find[*proto.NpcWindow](cl.take())
	if !ok || w3b.Buttons != BtnYesNo {
		t.Fatalf("expected confirm NpcWindow for Round 2 Stage 3, got %+v", w3b)
	}
	w.NpcWindowReply(pid, w3b.ID, w3b.Seq, BtnYes, "")

	wBonus, ok := find[*proto.NpcWindow](cl.take())
	if !ok || wBonus.Kind != "input" {
		t.Fatalf("expected bonus input NpcWindow, got %+v", wBonus)
	}
	bonusAns, ok := evalQuizMath(wBonus.Text)
	if !ok {
		t.Fatalf("failed to parse Stage 3 bonus math: %q", wBonus.Text)
	}
	w.NpcWindowReply(pid, wBonus.ID, wBonus.Seq, BtnOK, strconv.Itoa(bonusAns))
	msgs = cl.take()
	alert2, ok := find[*proto.NpcWindow](msgs)
	if !ok || alert2.Buttons != BtnOK || !strings.Contains(alert2.Text, "翻倍挑战成功") {
		t.Fatalf("expected double reward alert, got %s", fmtMsgs(msgs))
	}
	w.NpcWindowReply(pid, alert2.ID, alert2.Seq, BtnOK, "")
	cl.take()

	// Verify gold, items (1234 x3, 24147 x1), and quiz_total == 2.
	host := &worldScriptHost{w: w}
	w.Do(func() {
		p := w.players[pid]
		if p.char.Gold != 1500 {
			t.Errorf("expected gold 1500 (500+1000), got %d", p.char.Gold)
		}
		if cnt := w.countItem(p, 1234); cnt != 3 {
			t.Errorf("expected 3x item 1234 in bag, got %d", cnt)
		}
		if cnt := w.countItem(p, 24147); cnt != 1 {
			t.Errorf("expected 1x item 24147 in bag, got %d", cnt)
		}
		if got := host.GetCharData(pid, "quiz_total"); got != "2" {
			t.Errorf("expected quiz_total=2, got %q", got)
		}
	})

	// GM reloads Lua scripts; verify quiz_total persists via GetCharData and /lua quiz stats.
	w.GmCommand(int(gmChar.ID), "/reloadlua")
	gmMsgs := gmCl.take()
	if cm, ok := find[*proto.ChatMsg](gmMsgs); !ok || !strings.Contains(cm.Text, "脚本重载成功") {
		t.Fatalf("expected /reloadlua success reply, got %s", fmtMsgs(gmMsgs))
	}

	w.Do(func() {
		if got := host.GetCharData(pid, "quiz_total"); got != "2" {
			t.Fatalf("quiz_total should persist after /reloadlua, got %q", got)
		}
	})

	w.Chat(pid, "near", "/quiz stats", 0, 3)
	statsMsgs := cl.take()
	cm, ok := find[*proto.ChatMsg](statsMsgs)
	if !ok || !strings.Contains(cm.Text, "累计答对: 2 轮") || !strings.Contains(cm.Text, "最高连胜: 2") {
		t.Fatalf("expected /quiz stats to report 2 wins after reload, got %s", fmtMsgs(statsMsgs))
	}
}

func TestScriptWelcomeNPC(t *testing.T) {
	w, db, g := setupWithScripts(t)

	npc, ok := findScriptNPCByName(w, 1000, "活动使者")
	if !ok || npc.x != 92 || npc.y != 98 {
		t.Fatalf("expected 活动使者 at floor 1000 (92,98), got %+v ok=%v", npc, ok)
	}

	ax, ay, ok := adjacentWalkable(g, 1000, npc.x, npc.y)
	if !ok {
		t.Fatalf("no walkable tile adjacent to welcome NPC at (%d,%d)", npc.x, npc.y)
	}
	c := newChar(t, db, "welcomeuser", 1000, ax, ay)
	cl := &fakeClient{}
	w.Enter(c, cl)
	pid := int(c.ID)
	cl.take()

	openWelcomeMenu := func() *proto.NpcWindow {
		w.Talk(pid, npc.id)
		msgs := cl.take()
		win, ok := find[*proto.NpcWindow](msgs)
		if !ok || win.Kind != "select" || win.ID != npc.id {
			t.Fatalf("expected select menu from welcome NPC, got %s", fmtMsgs(msgs))
		}
		return win
	}

	// Option 1: Daily check-in -> gold +2000, item 1500 x1, item 1510 x1.
	menu := openWelcomeMenu()
	w.NpcWindowReply(pid, npc.id, menu.Seq, 0, "1")
	msgs := cl.take()
	alert, ok := find[*proto.NpcWindow](msgs)
	if !ok || alert.Buttons != BtnOK || !strings.Contains(alert.Text, "每日签到成功") {
		t.Fatalf("expected check-in success alert, got %s", fmtMsgs(msgs))
	}
	w.NpcWindowReply(pid, npc.id, alert.Seq, BtnOK, "")
	cl.take()

	w.Do(func() {
		p := w.players[pid]
		if p.char.Gold != 2000 {
			t.Errorf("expected gold 2000 after check-in, got %d", p.char.Gold)
		}
		if w.countItem(p, 1500) != 1 || w.countItem(p, 1510) != 1 {
			t.Errorf("expected items 1500 and 1510 in bag, got 1500=%d 1510=%d", w.countItem(p, 1500), w.countItem(p, 1510))
		}
	})

	// Duplicate check-in on same day must be rejected.
	menu = openWelcomeMenu()
	w.NpcWindowReply(pid, npc.id, menu.Seq, 0, "1")
	msgs = cl.take()
	dupAlert, ok := find[*proto.NpcWindow](msgs)
	if !ok || !strings.Contains(dupAlert.Text, "已经签到过了") {
		t.Fatalf("expected duplicate check-in rejection, got %s", fmtMsgs(msgs))
	}
	w.NpcWindowReply(pid, npc.id, dupAlert.Seq, BtnOK, "")
	cl.take()
	w.Do(func() {
		p := w.players[pid]
		if p.char.Gold != 2000 || w.countItem(p, 1500) != 1 || w.countItem(p, 1510) != 1 {
			t.Errorf("duplicate check-in should not grant extra rewards: gold=%d 1500=%d 1510=%d",
				p.char.Gold, w.countItem(p, 1500), w.countItem(p, 1510))
		}
	})

	// Option 2: Promo code "SA2026" -> pet 475 + item 1234 x2.
	menu = openWelcomeMenu()
	w.NpcWindowReply(pid, npc.id, menu.Seq, 0, "2")
	inWin, ok := find[*proto.NpcWindow](cl.take())
	if !ok || inWin.Kind != "input" {
		t.Fatalf("expected input window for promo code, got %+v", inWin)
	}
	w.NpcWindowReply(pid, npc.id, inWin.Seq, BtnOK, "SA2026")
	msgs = cl.take()
	promoAlert, ok := find[*proto.NpcWindow](msgs)
	if !ok || !strings.Contains(promoAlert.Text, "口令兑换成功") {
		t.Fatalf("expected promo success alert, got %s", fmtMsgs(msgs))
	}
	w.NpcWindowReply(pid, npc.id, promoAlert.Seq, BtnOK, "")
	cl.take()

	w.Do(func() {
		p := w.players[pid]
		if p.pets.Pets[0] == nil || p.pets.Pets[0].EnemyID != 475 {
			t.Errorf("expected pet 475 in slot 0, got %+v", p.pets.Pets[0])
		}
		if cnt := w.countItem(p, 1234); cnt != 2 {
			t.Errorf("expected 2x item 1234, got %d", cnt)
		}
	})

	// Duplicate promo code attempt must be rejected.
	menu = openWelcomeMenu()
	w.NpcWindowReply(pid, npc.id, menu.Seq, 0, "2")
	dupPromo, ok := find[*proto.NpcWindow](cl.take())
	if !ok || !strings.Contains(dupPromo.Text, "已经领取过") {
		t.Fatalf("expected duplicate promo rejection, got %+v", dupPromo)
	}
	w.NpcWindowReply(pid, npc.id, dupPromo.Seq, BtnOK, "")
	cl.take()
	w.Do(func() {
		p := w.players[pid]
		if p.pets.Pets[1] != nil {
			t.Errorf("duplicate promo should not grant second pet, got %+v", p.pets.Pets[1])
		}
		if cnt := w.countItem(p, 1234); cnt != 2 {
			t.Errorf("duplicate promo should not grant extra item 1234, got %d", cnt)
		}
	})

	// Option 3: Quick heal restores damaged player HP/MP and pet HP.
	w.Do(func() {
		p := w.players[pid]
		p.char.HP = 1
		p.char.MP = 0
		p.pets.Pets[0].HP = 1
	})
	menu = openWelcomeMenu()
	w.NpcWindowReply(pid, npc.id, menu.Seq, 0, "3")
	msgs = cl.take()
	healAlert, ok := find[*proto.NpcWindow](msgs)
	if !ok || !strings.Contains(healAlert.Text, "恢复完成") {
		t.Fatalf("expected quick heal alert, got %s", fmtMsgs(msgs))
	}
	st, ok := find[*proto.Status](msgs)
	if !ok || st.HP != st.MaxHp || st.Mp != st.MaxMp {
		t.Fatalf("expected full HP/MP status after heal, got %+v ok=%v", st, ok)
	}
	w.NpcWindowReply(pid, npc.id, healAlert.Seq, BtnOK, "")
	cl.take()

	w.Do(func() {
		p := w.players[pid]
		maxHP, maxMP := w.maxHPMP(p)
		if p.char.HP != -1 && p.char.HP != maxHP {
			t.Errorf("expected full player HP (%d), got %d", maxHP, p.char.HP)
		}
		if p.char.MP != maxMP {
			t.Errorf("expected full player MP (%d), got %d", maxMP, p.char.MP)
		}
		petDerive, _ := w.petDerive(p.pets.Pets[0])
		if p.pets.Pets[0].HP != petDerive.HP {
			t.Errorf("expected full pet HP (%d), got %d", petDerive.HP, p.pets.Pets[0].HP)
		}
	})
}

func winBattleAgainstNPC(t *testing.T, w *World, g *data.Game, pid int, cl *fakeClient, npc scriptNPCInfo) {
	t.Helper()
	ax, ay, ok := adjacentWalkable(g, npc.floor, npc.x, npc.y)
	if !ok {
		t.Fatalf("no walkable tile near monster %s (%d,%d)", npc.name, npc.x, npc.y)
	}
	w.Do(func() {
		p := w.players[pid]
		w.placeOnFloor(p, npc.floor, ax, ay, 0)
	})
	cl.take()

	w.Talk(pid, npc.id)
	msgs := cl.take()
	st, ok := find[*proto.BattleStart](msgs)
	if !ok {
		t.Fatalf("expected BattleStart when engaging %s (id=%d), got %s", npc.name, npc.id, fmtMsgs(msgs))
	}

	dead := map[int]bool{}
	var enemySlots []int
	for _, fi := range st.Fighters {
		if fi.Slot >= 10 {
			enemySlots = append(enemySlots, fi.Slot)
		}
	}
	if len(enemySlots) == 0 {
		t.Fatalf("BattleStart has no enemies: %+v", st)
	}

	var end *proto.BattleEnd
	for turn := 0; turn < 60 && end == nil; turn++ {
		target := enemySlots[len(enemySlots)-1]
		for _, slot := range enemySlots {
			if !dead[slot] {
				target = slot
				break
			}
		}
		w.BattleCommand(pid, "attack", target, -1)
		turnMsgs := cl.take()
		for _, tm := range collectMsgs[*proto.BattleTurn](turnMsgs) {
			for _, ev := range tm.Events {
				if ev.Dead || ev.Fly > 0 {
					dead[ev.Target] = true
				}
			}
		}
		if e, ok := find[*proto.BattleEnd](turnMsgs); ok {
			end = e
		}
	}
	if end == nil || end.Result != "win" {
		t.Fatalf("expected battle win against %s, got end=%+v", npc.name, end)
	}
}

func TestScriptMonsterSiegeNow(t *testing.T) {
	w, db, g := setupWithScripts(t)
	w.GMs = map[string]bool{"siegegm": true}

	gmChar := newChar(t, db, "siegegm", 1000, 80, 92)
	gmCl := &gmClient{account: "siegegm"}
	w.Enter(gmChar, gmCl)
	gmID := int(gmChar.ID)
	gmCl.take()

	// Hero buffed to clear all 3 waves cleanly in combat.
	heroChar := newChar(t, db, "siegehero", 1000, 80, 94)
	heroCl := &fakeClient{}
	w.Enter(heroChar, heroCl)
	heroID := int(heroChar.ID)
	w.Do(func() {
		p := w.players[heroID]
		p.char.Level = 50
		p.char.Vital = 1000
		p.char.Str = 1000
		p.char.Tgh = 1000
		p.char.Dex = 1000
		p.char.HP = -1
	})
	heroCl.take()

	// GM starts siege immediately via Chat.
	w.Chat(gmID, "near", "/lua siege start now", 0, 3)

	// Verify yellow world announcement and 4 Wave 1 monsters on floor 1000.
	heroMsgs := heroCl.take()
	var wave1Announced bool
	for _, cm := range collectMsgs[*proto.ChatMsg](heroMsgs) {
		if cm.Channel == "world" && cm.Color == 4 && strings.Contains(cm.Text, "第 1 波") {
			wave1Announced = true
		}
	}
	if !wave1Announced {
		t.Fatalf("expected yellow Wave 1 announcement, got %s", fmtMsgs(heroMsgs))
	}

	wave1 := listSiegeNPCs(w, 1000)
	if len(wave1) != 4 {
		t.Fatalf("expected 4 Wave 1 monsters, got %d (%+v)", len(wave1), wave1)
	}

	// Duplicate /lua siege start while active must be rejected idempotently.
	gmCl.take()
	w.Chat(gmID, "near", "/lua siege start", 0, 3)
	dupMsgs := gmCl.take()
	if cm, ok := find[*proto.ChatMsg](dupMsgs); !ok || !strings.Contains(cm.Text, "已经在进行中") {
		t.Fatalf("expected idempotent rejection on duplicate siege start, got %s", fmtMsgs(dupMsgs))
	}
	if got := len(listSiegeNPCs(w, 1000)); got != 4 {
		t.Fatalf("duplicate siege start should not change monster count, got %d", got)
	}

	host := &worldScriptHost{w: w}
	var prevGold, prevScore, prevLevel, prevExp int
	w.Do(func() {
		p := w.players[heroID]
		prevLevel, prevExp = p.char.Level, p.char.Exp
	})
	var bossAnnounced, victoryAnnounced bool

	// Fight through Wave 1 -> Wave 2 -> Wave 3.
	for waveIdx, expectedCount := range []int{4, 3, 3} {
		monsters := listSiegeNPCs(w, 1000)
		if len(monsters) != expectedCount {
			t.Fatalf("Wave %d: expected %d monsters, got %d", waveIdx+1, expectedCount, len(monsters))
		}
		for _, m := range monsters {
			// Ensure hero is on floor 1000 and observe disappear on victory.
			gmCl.take()
			winBattleAgainstNPC(t, w, g, heroID, heroCl, m)

			// Verify monster despawned (ObjDisappear sent to GM observer on floor 1000).
			gmMsgs := gmCl.take()
			disappeared := false
			for _, d := range collectMsgs[*proto.ObjDisappear](gmMsgs) {
				for _, id := range d.IDs {
					if id == m.id {
						disappeared = true
					}
				}
			}
			for _, cm := range collectMsgs[*proto.ChatMsg](gmMsgs) {
				if cm.Channel == "world" && strings.Contains(cm.Text, "斩杀了首领") {
					bossAnnounced = true
				}
				if cm.Channel == "world" && strings.Contains(cm.Text, "萨姆吉尔村守卫胜利") {
					victoryAnnounced = true
				}
			}
			if !disappeared {
				t.Errorf("Wave %d monster %s (id=%d) did not trigger ObjDisappear", waveIdx+1, m.name, m.id)
			}

			w.Do(func() {
				p := w.players[heroID]
				if p.char.Gold <= prevGold {
					t.Errorf("gold did not increase after defeating %s: prev=%d cur=%d", m.name, prevGold, p.char.Gold)
				}
				prevGold = p.char.Gold
				if p.char.Level < prevLevel || (p.char.Level == prevLevel && p.char.Exp <= prevExp) {
					t.Errorf("exp/level did not increase after defeating %s: prev=(%d,%d) cur=(%d,%d)",
						m.name, prevLevel, prevExp, p.char.Level, p.char.Exp)
				}
				prevLevel, prevExp = p.char.Level, p.char.Exp
				score, _ := strconv.Atoi(host.GetCharData(heroID, "siege_score"))
				if score <= prevScore {
					t.Errorf("siege_score did not increase after defeating %s: prev=%d cur=%d", m.name, prevScore, score)
				}
				prevScore = score
			})
		}
	}

	// Verify Wave 3 boss rewards (item 24148 + pet 352), server victory announcement, clean floor, and idle state.
	w.Do(func() {
		p := w.players[heroID]
		if w.countItem(p, 24148) != 1 {
			t.Errorf("expected item 24148 from boss defeat, got %d", w.countItem(p, 24148))
		}
		hasBossPet := false
		for _, pet := range p.pets.Pets {
			if pet != nil && pet.EnemyID == 352 {
				hasBossPet = true
			}
		}
		if !hasBossPet {
			t.Errorf("expected boss pet 352 after defeating boss")
		}
	})

	if rem := listSiegeNPCs(w, 1000); len(rem) != 0 {
		t.Fatalf("expected 0 siege monsters left on floor 1000, got %+v", rem)
	}
	if !bossAnnounced {
		t.Errorf("expected boss defeat announcement")
	}
	if !victoryAnnounced {
		t.Errorf("expected server victory announcement after Wave 3 cleared")
	}

	// Verify victory broadcast was sent and siege status is back to idle.
	gmCl.take()
	w.Chat(gmID, "near", "/lua siege status", 0, 3)
	statusMsgs := gmCl.take()
	if cm, ok := find[*proto.ChatMsg](statusMsgs); !ok || !strings.Contains(cm.Text, "空闲") {
		t.Fatalf("expected siege status to return to idle, got %s", fmtMsgs(statusMsgs))
	}
}

func TestScriptReloadCleanup(t *testing.T) {
	w, db, _ := setupWithScripts(t)
	w.GMs = map[string]bool{"reloadgm": true}

	// Place GM and non-GM viewer at (82, 94) on floor 1000 so all example & Wave 1 NPCs are within ViewRadius (16).
	gmChar := newChar(t, db, "reloadgm", 1000, 82, 94)
	gmCl := &gmClient{account: "reloadgm"}
	w.Enter(gmChar, gmCl)
	gmID := int(gmChar.ID)
	gmCl.take()

	viewerChar := newChar(t, db, "viewer", 1000, 82, 95)
	viewerCl := &fakeClient{}
	w.Enter(viewerChar, viewerCl)
	viewerID := int(viewerChar.ID)
	viewerCl.take()

	// Start siege so Wave 1 monsters spawn alongside 猜题考官 and 活动使者.
	w.Chat(gmID, "near", "/lua siege start now", 0, 3)
	viewerMsgs := viewerCl.take()
	appearedBefore := map[int]bool{}
	for _, ap := range collectMsgs[*proto.ObjAppear](viewerMsgs) {
		for _, o := range ap.Objs {
			appearedBefore[o.ID] = true
		}
	}

	var oldQuizID, oldWelcomeID int
	oldAllIDs := map[int]string{}
	w.Do(func() {
		v := w.players[viewerID]
		for id, n := range w.scriptNPCs {
			oldAllIDs[id] = n.name
			if n.name == "猜题考官" {
				oldQuizID = id
			} else if n.name == "活动使者" {
				oldWelcomeID = id
			}
			if !v.visible[id] {
				t.Errorf("viewer does not see dynamic NPC %s (id=%d) at (%d,%d)", n.name, id, n.x, n.y)
			}
		}
	})
	if len(oldAllIDs) != 6 || oldQuizID == 0 || oldWelcomeID == 0 {
		t.Fatalf("expected 6 dynamic NPCs (2 example + 4 wave1), got %+v", oldAllIDs)
	}
	for id, name := range oldAllIDs {
		if id != oldQuizID && id != oldWelcomeID && !appearedBefore[id] {
			t.Errorf("viewer did not receive ObjAppear for Wave 1 monster %s (id=%d)", name, id)
		}
	}

	// GM executes /reloadlua via GmCommand.
	gmCl.take()
	w.GmCommand(gmID, "/reloadlua")
	gmMsgs := gmCl.take()
	if cm, ok := find[*proto.ChatMsg](gmMsgs); !ok || !strings.Contains(cm.Text, "脚本重载成功") {
		t.Fatalf("expected /reloadlua success, got %s", fmtMsgs(gmMsgs))
	}

	// Verify ObjDisappear sent for all 6 old dynamic NPCs and ObjAppear sent for freshly respawned NPCs.
	reloadMsgs := viewerCl.take()
	disappeared := map[int]bool{}
	for _, dis := range collectMsgs[*proto.ObjDisappear](reloadMsgs) {
		for _, id := range dis.IDs {
			disappeared[id] = true
		}
	}
	for oldID, name := range oldAllIDs {
		if !disappeared[oldID] {
			t.Errorf("expected ObjDisappear for old dynamic NPC %s (id=%d)", name, oldID)
		}
	}

	appearedAfter := map[int]bool{}
	for _, ap := range collectMsgs[*proto.ObjAppear](reloadMsgs) {
		for _, o := range ap.Objs {
			appearedAfter[o.ID] = true
		}
	}

	if rem := listSiegeNPCs(w, 1000); len(rem) != 0 {
		t.Fatalf("expected 0 siege monsters on floor 1000 after reload, got %+v", rem)
	}

	newQuiz, ok := findScriptNPCByName(w, 1000, "猜题考官")
	if !ok || newQuiz.id < scriptNpcIDBase || newQuiz.id == oldQuizID {
		t.Fatalf("expected freshly respawned 猜题考官 with new ID >= %d (old=%d), got %+v ok=%v",
			scriptNpcIDBase, oldQuizID, newQuiz, ok)
	}
	if !appearedAfter[newQuiz.id] {
		t.Errorf("expected ObjAppear for respawned 猜题考官 (id=%d)", newQuiz.id)
	}
	newWelcome, ok := findScriptNPCByName(w, 1000, "活动使者")
	if !ok || newWelcome.id < scriptNpcIDBase || newWelcome.id == oldWelcomeID {
		t.Fatalf("expected freshly respawned 活动使者 with new ID >= %d (old=%d), got %+v ok=%v",
			scriptNpcIDBase, oldWelcomeID, newWelcome, ok)
	}
	if !appearedAfter[newWelcome.id] {
		t.Errorf("expected ObjAppear for respawned 活动使者 (id=%d)", newWelcome.id)
	}

	// Non-GM /quiz works immediately after reload.
	w.Chat(viewerID, "near", "/quiz", 0, 3)
	quizWin, ok := find[*proto.NpcWindow](viewerCl.take())
	if !ok || quizWin.Kind != "select" {
		t.Fatalf("expected /quiz to open select window after reload, got %+v ok=%v", quizWin, ok)
	}
}

func TestScriptMonsterSiegePatrol(t *testing.T) {
	w, db, g := setupWithScripts(t)
	w.GMs = map[string]bool{"patrolgm": true}
	f1000 := g.Floors[1000]

	gmChar := newChar(t, db, "patrolgm", 1000, 80, 90)
	gmCl := &gmClient{account: "patrolgm"}
	w.Enter(gmChar, gmCl)
	gmID := int(gmChar.ID)
	gmCl.take()

	fighterChar := newChar(t, db, "busyfighter", 1000, 79, 88)
	fighterCl := &fakeClient{}
	w.Enter(fighterChar, fighterCl)
	fighterID := int(fighterChar.ID)
	fighterCl.take()

	w.Chat(gmID, "near", "/lua siege start now", 0, 3)
	gmCl.take()

	initial := listSiegeNPCs(w, 1000)
	if len(initial) != 4 {
		t.Fatalf("expected 4 Wave 1 siege monsters, got %d", len(initial))
	}
	anchors := map[int][2]int{}
	for _, m := range initial {
		anchors[m.id] = [2]int{m.x, m.y}
	}

	// Engage the first monster in combat so it becomes busy (must NOT move while fighting).
	busyTarget := initial[0]
	ax, ay, ok := adjacentWalkable(g, 1000, busyTarget.x, busyTarget.y)
	if !ok {
		t.Fatalf("no adjacent walkable tile near (%d,%d)", busyTarget.x, busyTarget.y)
	}
	w.Do(func() {
		w.placeOnFloor(w.players[fighterID], 1000, ax, ay, 0)
	})
	fighterCl.take()
	w.Talk(fighterID, busyTarget.id)
	if _, ok := find[*proto.BattleStart](fighterCl.take()); !ok {
		t.Fatal("expected BattleStart when engaging busyTarget")
	}
	gmCl.take()

	// Drive 20 patrol ticks (each >= 1s apart so 900ms PATROL_MS fires every iteration).
	base := time.Now()
	for step := 1; step <= 20; step++ {
		w.Do(func() {
			w.scripts.Tick(base.Add(time.Duration(step) * time.Second))
		})
	}

	after := listSiegeNPCs(w, 1000)
	if len(after) != 4 {
		t.Fatalf("expected 4 Wave 1 monsters still alive, got %d", len(after))
	}

	seenPos := map[[2]int]int{}
	movedIdle := 0
	w.Do(func() {
		for _, m := range after {
			if prevID, dup := seenPos[[2]int{m.x, m.y}]; dup {
				t.Errorf("monsters %d and %d overlapped at (%d,%d)", prevID, m.id, m.x, m.y)
			}
			seenPos[[2]int{m.x, m.y}] = m.id

			if !w.isTerrainOpenForScript(f1000, m.x, m.y) || w.nearWarp(1000, m.x, m.y, 1) {
				t.Errorf("monster %s (%d) walked onto invalid/building/warp tile (%d,%d)", m.name, m.id, m.x, m.y)
			}
			anc := anchors[m.id]
			if m.id == busyTarget.id {
				if m.x != anc[0] || m.y != anc[1] {
					t.Errorf("in-battle monster %d moved from (%d,%d) to (%d,%d)", m.id, anc[0], anc[1], m.x, m.y)
				}
			} else {
				if max(abs(m.x-anc[0]), abs(m.y-anc[1])) > 5 {
					t.Errorf("monster %d exceeded ROAM_RADIUS=5 from (%d,%d): at (%d,%d)", m.id, anc[0], anc[1], m.x, m.y)
				}
				if m.x != anc[0] || m.y != anc[1] {
					movedIdle++
				}
			}
		}
	})
	if movedIdle == 0 {
		t.Fatal("expected idle siege monsters to patrol away from spawn anchors across 20 ticks")
	}
	if moves := collectMsgs[*proto.ObjMove](gmCl.take()); len(moves) == 0 {
		t.Fatal("expected GM observer to receive ObjMove packets from patrolling siege monsters")
	}
}
