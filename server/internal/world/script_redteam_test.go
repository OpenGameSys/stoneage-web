package world

import (
	"context"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/script"
	"sa/server/internal/store"
)

func setupRedTeamWorld(t *testing.T, name string, seed int64, cfg script.Config) (*World, store.Store, *data.Game) {
	t.Helper()
	const gamedataDir = "../../../gamedata"
	if _, err := os.Stat(gamedataDir); err != nil {
		t.Skip("没有原版数据")
	}
	gameOnce.Do(func() { gameOnce.g, gameOnce.err = data.Load(gamedataDir) })
	if gameOnce.err != nil {
		t.Fatal(gameOnce.err)
	}
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "w.db"))
	if err != nil {
		t.Fatal(err)
	}
	w := New(gameOnce.g, db, slog.New(slog.NewTextHandler(io.Discard, nil)), seed)
	w.Name = name
	if err := w.EnableScripts(cfg); err != nil {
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

func writeLuaFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func copyDirTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatalf("copyDirTree %s -> %s: %v", src, dst, err)
	}
}

// 1. CPU infinite loop hard-stop:
// `/lua spin` runs `while true do end` and must abort in <500ms without panicking
// or degrading subsequent `/lua ping`, movement, or chat on that line.
func TestRedTeamCPUInfiniteLoop(t *testing.T) {
	dir := t.TempDir()
	writeLuaFile(t, filepath.Join(dir, "init.lua"), `
		sa.on_command("spin", { desc = "infinite loop", gm_only = false }, function(p, args)
			while true do end
		end)
		sa.on_command("ping", { desc = "ping", gm_only = false }, function(p, args)
			p:sys_msg("pong")
		end)
	`)

	w, db, g := setupRedTeamWorld(t, "红队测试一线", 1, script.Config{ScriptsDir: dir})
	f := g.Floors[1000]
	p1Char := newChar(t, db, "spinner", 1000, 77, 92)
	p1Cl := &fakeClient{}
	w.Enter(p1Char, p1Cl)
	pid1 := int(p1Char.ID)
	p1Cl.take()

	p2Char := newChar(t, db, "observer", 1000, 78, 92)
	p2Cl := &fakeClient{}
	w.Enter(p2Char, p2Cl)
	pid2 := int(p2Char.ID)
	p2Cl.take()
	p1Cl.take()

	start := time.Now()
	w.Chat(pid1, "near", "/spin", 0, 3)
	elapsed := time.Since(start)

	if elapsed >= 500*time.Millisecond {
		t.Fatalf("CPU infinite loop took too long: %s (expected < 500ms)", elapsed)
	}
	if w.Panics() != 0 {
		t.Fatalf("expected w.Panics() == 0, got %d", w.Panics())
	}

	spinMsgs := p1Cl.take()
	errMsg, ok := find[*proto.ChatMsg](spinMsgs)
	if !ok || errMsg.Color != colorRed {
		t.Fatalf("expected red quota error message for /lua spin, got %s", fmtMsgs(spinMsgs))
	}

	// Subsequent /lua ping must work normally.
	w.Chat(pid1, "near", "/ping", 0, 3)
	pingMsgs := p1Cl.take()
	if cm, ok := find[*proto.ChatMsg](pingMsgs); !ok || !strings.Contains(cm.Text, "pong") {
		t.Fatalf("expected pong after CPU abort, got %s", fmtMsgs(pingMsgs))
	}

	// Subsequent movement and chat on the same line must succeed.
	moveDir, ok := walkableStep(g, f, 77, 92)
	if !ok {
		t.Fatal("no walkable step from (77,92) on floor 1000")
	}
	w.Move(pid1, 77, 92, moveDir)
	if mv, ok := find[*proto.ObjMove](p2Cl.take()); !ok || mv.ID != pid1 {
		t.Fatalf("expected observer %d to receive ObjMove for player %d after /lua spin", pid2, pid1)
	}

	w.Chat(pid1, "near", "still alive", 0, 3)
	if cm, ok := find[*proto.ChatMsg](p2Cl.take()); !ok || cm.Text != "still alive" {
		t.Fatalf("expected observer to receive normal chat after /lua spin, got %+v ok=%v", cm, ok)
	}
	if w.Panics() != 0 {
		t.Fatalf("expected w.Panics() == 0, got %d", w.Panics())
	}
}

// 2. Memory bomb hard-stop:
// String doubling (`s = s .. s`) and large table allocation are aborted at quota
// (`ScriptMemLimitMB = 4`) while the line remains healthy and responsive.
func TestRedTeamMemoryBomb(t *testing.T) {
	dir := t.TempDir()
	writeLuaFile(t, filepath.Join(dir, "init.lua"), `
		sa.on_command("strbomb", { gm_only = false }, function(p, args)
			local s = "a"
			for i = 1, 30 do
				s = s .. s
			end
			p:sys_msg("strbomb_unexpected:" .. #s)
		end)
		sa.on_command("tblbomb", { gm_only = false }, function(p, args)
			local t = {}
			for i = 1, 500000 do
				t[i] = { i, i + 1, i + 2, "payload_padding_data" }
			end
			p:sys_msg("tblbomb_unexpected:" .. #t)
		end)
		sa.on_command("ping", { gm_only = false }, function(p, args)
			p:sys_msg("pong")
		end)
	`)

	w, db, _ := setupRedTeamWorld(t, "内存炸弹测线", 1, script.Config{
		ScriptsDir: dir,
		MemLimitMB: 4,
	})
	c := newChar(t, db, "bomber", 1000, 77, 92)
	cl := &fakeClient{}
	w.Enter(c, cl)
	pid := int(c.ID)
	cl.take()

	// String doubling bomb
	w.Chat(pid, "near", "/strbomb", 0, 3)
	msgs := cl.take()
	if cm, ok := find[*proto.ChatMsg](msgs); !ok || cm.Color != colorRed || strings.Contains(cm.Text, "unexpected") {
		t.Fatalf("expected strbomb quota abort, got %s", fmtMsgs(msgs))
	}
	if w.Panics() != 0 {
		t.Fatalf("expected w.Panics() == 0 after strbomb, got %d", w.Panics())
	}

	// Table growth bomb
	w.Chat(pid, "near", "/tblbomb", 0, 3)
	msgs = cl.take()
	if cm, ok := find[*proto.ChatMsg](msgs); !ok || cm.Color != colorRed || strings.Contains(cm.Text, "unexpected") {
		t.Fatalf("expected tblbomb quota abort, got %s", fmtMsgs(msgs))
	}
	if w.Panics() != 0 {
		t.Fatalf("expected w.Panics() == 0 after tblbomb, got %d", w.Panics())
	}

	// Line continues serving /lua ping
	w.Chat(pid, "near", "/ping", 0, 3)
	msgs = cl.take()
	if cm, ok := find[*proto.ChatMsg](msgs); !ok || !strings.Contains(cm.Text, "pong") {
		t.Fatalf("expected pong after memory bombs, got %s", fmtMsgs(msgs))
	}
	if w.Panics() != 0 {
		t.Fatalf("expected w.Panics() == 0, got %d", w.Panics())
	}
}

// 3. Sandbox & path traversal interception:
// Forbidden stdlibs/functions must be nil and traversal/escape `require` calls
// must be blocked without leaking host filesystem paths.
func TestRedTeamSandboxAndPathTraversal(t *testing.T) {
	parentDir := t.TempDir()
	dir := filepath.Join(parentDir, "scripts")
	writeLuaFile(t, filepath.Join(parentDir, "outside.lua"), `return { secret = 1 }`)
	writeLuaFile(t, filepath.Join(dir, "api.meta.lua"), `---@meta`)
	writeLuaFile(t, filepath.Join(dir, "sub", "ok.lua"), `return { ok = true }`)
	if err := os.Symlink(filepath.Join(parentDir, "outside.lua"), filepath.Join(dir, "sym_escape.lua")); err != nil {
		t.Logf("symlink creation skipped: %v", err)
	}

	writeLuaFile(t, filepath.Join(dir, "init.lua"), `
		sa.on_command("probe", { gm_only = false }, function(p, args)
			local forbidden = { "io", "os", "debug", "go", "package", "dofile", "loadfile", "load", "collectgarbage" }
			for _, name in ipairs(forbidden) do
				if _G[name] ~= nil then
					p:set_data("leak_" .. name, tostring(_G[name]))
				end
			end

			local targets = {
				"../../config",
				"../go.mod",
				"../outside",
				"api.meta",
				"api.meta.lua",
				"/etc/passwd",
				"sub/ok",
				"sub\\ok",
				"sym_escape",
				"..",
				".dot",
			}
			for i, mod in ipairs(targets) do
				local ok, err = pcall(require, mod)
				p:set_data("req_ok_" .. i, tostring(ok))
				p:set_data("req_err_" .. i, tostring(err))
			end
			p:sys_msg("probe_done")
		end)
	`)

	w, db, _ := setupRedTeamWorld(t, "沙箱测试线", 1, script.Config{ScriptsDir: dir})
	c := newChar(t, db, "sandboxer", 1000, 77, 92)
	cl := &fakeClient{}
	w.Enter(c, cl)
	pid := int(c.ID)
	cl.take()

	w.Chat(pid, "near", "/probe", 0, 3)
	msgs := cl.take()
	if cm, ok := find[*proto.ChatMsg](msgs); !ok || !strings.Contains(cm.Text, "probe_done") {
		t.Fatalf("expected probe_done, got %s", fmtMsgs(msgs))
	}

	realDir, _ := filepath.EvalSymlinks(dir)
	realParent, _ := filepath.EvalSymlinks(parentDir)
	host := &worldScriptHost{w: w}
	w.Do(func() {
		for _, name := range []string{"io", "os", "debug", "go", "package", "dofile", "loadfile", "load", "collectgarbage"} {
			if got := host.GetCharData(pid, "leak_"+name); got != "" {
				t.Errorf("forbidden global %s was non-nil: %q", name, got)
			}
		}
		for i := 1; i <= 11; i++ {
			okVal := host.GetCharData(pid, "req_ok_"+strconv.Itoa(i))
			errVal := host.GetCharData(pid, "req_err_"+strconv.Itoa(i))
			if okVal != "false" {
				t.Errorf("require target #%d unexpectedly succeeded (ok=%q err=%q)", i, okVal, errVal)
			}
			for _, sensitive := range []string{dir, parentDir, realDir, realParent} {
				if sensitive != "" && strings.Contains(errVal, sensitive) {
					t.Errorf("require error #%d leaked host path %q: %q", i, sensitive, errVal)
				}
			}
		}
	})
	if w.Panics() != 0 {
		t.Fatalf("expected w.Panics() == 0, got %d", w.Panics())
	}
}

// 4. Dangling handle safety:
// Case A: Player opens a Lua NPC window (confirm/select), disconnects, and logs back in
// with same or different character -> old window token/reply or post-disconnect callback
// does not panic or corrupt the new session.
// Case B: Player opens a Lua NPC window (npcID >= 3_000_000), another command/timer
// despawns that NPC while the window is open, then player submits NpcWindowReply ->
// no panic, clean refusal/closure, and stale callback is not invoked.
func TestRedTeamDanglingHandleSafety(t *testing.T) {
	dir := t.TempDir()
	writeLuaFile(t, filepath.Join(dir, "init.lua"), `
		local captured_p = nil
		local active_npc = nil

		local function spawn_test_npc()
			local npc = sa.world.spawn_npc({
				name = "临时考官",
				sprite = 16033,
				floor = 1000,
				x = 75,
				y = 92,
				dir = 4,
			})
			npc:on_talk(function(p)
				p:confirm("动态NPC窗口测试，继续吗？", function(yes)
					sa.kv.set("npc_cb", "fired:" .. tostring(yes))
				end)
			end)
			active_npc = npc
			return npc
		end

		spawn_test_npc()

		sa.on_command("win_confirm", { gm_only = false }, function(p, args)
			captured_p = p
			p:confirm("确认操作？", function(yes)
				sa.kv.set("cmd_confirm_cb", "fired:" .. tostring(yes))
			end)
		end)

		sa.on_command("win_select", { gm_only = false }, function(p, args)
			p:select("选择测试", { "选项一", "选项二" }, function(idx, label)
				sa.kv.set("cmd_select_cb", tostring(idx) .. ":" .. tostring(label))
			end)
		end)

		sa.on_command("probe_captured", { gm_only = false }, function(p, args)
			if captured_p == nil then
				p:sys_msg("no_captured")
				return
			end
			if not captured_p:is_online() then
				-- Calling methods on offline PlayerHandle must be safe no-op.
				assert(captured_p:confirm("offline?", function() sa.kv.set("offline_cb", "1") end) == false)
				assert(captured_p:sys_msg("offline") == nil)
				p:sys_msg("captured_offline_ok")
			else
				p:sys_msg("captured_online")
			end
		end)

		sa.on_command("despawn_npc", { gm_only = false }, function(p, args)
			if active_npc and active_npc:is_valid() then
				active_npc:despawn()
			end
		end)

		sa.on_command("respawn_despawn_timer", { gm_only = false }, function(p, args)
			local n = spawn_test_npc()
			sa.after(60000, function()
				if n:is_valid() then
					n:despawn()
				end
			end)
			p:sys_msg("respawned:" .. tostring(n:id()))
		end)
	`)

	w, db, _ := setupRedTeamWorld(t, "悬空句柄测线", 1, script.Config{ScriptsDir: dir})
	host := &worldScriptHost{w: w}

	// Case A: confirm -> disconnect -> stale reply -> same char relogin -> new session works;
	// select -> disconnect -> different char login -> stale reply ignored.
	c1 := newChar(t, db, "dangleA", 1000, 76, 92)
	cl1 := &fakeClient{}
	w.Enter(c1, cl1)
	pid1 := int(c1.ID)
	cl1.take()

	c2 := newChar(t, db, "dangleB", 1000, 77, 92)
	cl2 := &fakeClient{}
	w.Enter(c2, cl2)
	pid2 := int(c2.ID)
	cl2.take()

	w.Chat(pid1, "near", "/win_confirm", 0, 3)
	wConfirm, ok := find[*proto.NpcWindow](cl1.take())
	if !ok || wConfirm.Kind != "message" || wConfirm.Buttons != BtnYesNo {
		t.Fatalf("expected confirm window, got %+v ok=%v", wConfirm, ok)
	}

	// Disconnect pid1 while confirm window is open.
	w.Leave(pid1, cl1)

	// Post-disconnect probe via pid2 on captured_p while pid1 is offline.
	w.Chat(pid2, "near", "/probe_captured", 0, 3)
	if cm, ok := find[*proto.ChatMsg](cl2.take()); !ok || !strings.Contains(cm.Text, "captured_offline_ok") {
		t.Fatalf("expected captured_offline_ok, got %+v ok=%v", cm, ok)
	}

	// Stale window reply while offline must do nothing.
	w.NpcWindowReply(pid1, wConfirm.ID, wConfirm.Seq, BtnYes, "")

	// Same character logs back in with new client.
	cl1b := &fakeClient{}
	w.Enter(c1, cl1b)
	cl1b.take()

	// Stale reply from previous session must NOT fire old callback or corrupt session.
	w.NpcWindowReply(pid1, wConfirm.ID, wConfirm.Seq, BtnYes, "")
	w.Do(func() {
		if got := host.GetKV("cmd_confirm_cb"); got != "" {
			t.Fatalf("stale confirm callback fired after disconnect/relogin: %q", got)
		}
		if got := host.GetKV("offline_cb"); got != "" {
			t.Fatalf("offline confirm callback unexpectedly fired: %q", got)
		}
	})

	// New session opens select window, disconnects, then different char sends stale reply.
	w.Chat(pid1, "near", "/win_select", 0, 3)
	wSelect, ok := find[*proto.NpcWindow](cl1b.take())
	if !ok || wSelect.Kind != "select" {
		t.Fatalf("expected select window on relogged session, got %+v ok=%v", wSelect, ok)
	}
	w.Leave(pid1, cl1b)

	// Different character c3 logs in and stale replies are sent for pid1 & pid3.
	c3 := newChar(t, db, "dangleC", 1000, 78, 92)
	cl3 := &fakeClient{}
	w.Enter(c3, cl3)
	pid3 := int(c3.ID)
	cl3.take()

	w.NpcWindowReply(pid1, wSelect.ID, wSelect.Seq, 0, "1")
	w.NpcWindowReply(pid3, wSelect.ID, wSelect.Seq, 0, "1")
	w.Do(func() {
		if got := host.GetKV("cmd_select_cb"); got != "" {
			t.Fatalf("stale select callback fired after disconnect: %q", got)
		}
	})

	// c3 opens a fresh select window and completes it cleanly.
	w.Chat(pid3, "near", "/win_select", 0, 3)
	wSelect3, ok := find[*proto.NpcWindow](cl3.take())
	if !ok || wSelect3.Kind != "select" {
		t.Fatalf("expected fresh select window for c3, got %+v ok=%v", wSelect3, ok)
	}
	w.NpcWindowReply(pid3, wSelect3.ID, wSelect3.Seq, 0, "2")
	w.Do(func() {
		if got := host.GetKV("cmd_select_cb"); got != "2:选项二" {
			t.Fatalf("expected fresh select callback '2:选项二', got %q", got)
		}
	})

	// Case B1: Dynamic NPC (npcID >= 3_000_000) despawned by command while window is open.
	npc, ok := findScriptNPCByName(w, 1000, "临时考官")
	if !ok || npc.id < scriptNpcIDBase {
		t.Fatalf("expected dynamic NPC id >= %d, got %+v ok=%v", scriptNpcIDBase, npc, ok)
	}
	w.Do(func() {
		w.placeOnFloor(w.players[pid3], 1000, 76, 92, 0)
	})
	cl3.take()

	w.Talk(pid3, npc.id)
	npcWin, ok := find[*proto.NpcWindow](cl3.take())
	if !ok || npcWin.ID != npc.id || npcWin.Buttons != BtnYesNo {
		t.Fatalf("expected dynamic NPC confirm window, got %+v ok=%v", npcWin, ok)
	}

	// Despawn NPC via another player's command while window is open.
	w.Chat(pid2, "near", "/despawn_npc", 0, 3)
	w.Do(func() {
		if w.players[pid3].window != nil {
			t.Fatalf("expected p.window to be cleared on NPC despawn, got %+v", w.players[pid3].window)
		}
	})

	// Submit reply to despawned NPC's window -> clean refusal/no-op, no panic, no callback.
	w.NpcWindowReply(pid3, npc.id, npcWin.Seq, BtnYes, "")
	w.Do(func() {
		if got := host.GetKV("npc_cb"); got != "" {
			t.Fatalf("stale NPC callback fired after command despawn: %q", got)
		}
	})

	// Case B2: Dynamic NPC despawned by timer while window is open.
	w.Chat(pid2, "near", "/respawn_despawn_timer", 0, 3)
	npc2, ok := findScriptNPCByName(w, 1000, "临时考官")
	if !ok || npc2.id < scriptNpcIDBase || npc2.id == npc.id {
		t.Fatalf("expected new dynamic NPC, got %+v ok=%v", npc2, ok)
	}
	cl3.take()
	w.Talk(pid3, npc2.id)
	npcWin2, ok := find[*proto.NpcWindow](cl3.take())
	if !ok || npcWin2.ID != npc2.id {
		t.Fatalf("expected confirm window from npc2, got %+v ok=%v", npcWin2, ok)
	}

	// Advance script Tick past 60s timer so timer despawns npc2 deterministically.
	w.Do(func() {
		w.scripts.Tick(time.Now().Add(65 * time.Second))
	})
	if _, stillThere := findScriptNPCByName(w, 1000, "临时考官"); stillThere {
		t.Fatal("expected timer to despawn npc2")
	}

	w.NpcWindowReply(pid3, npc2.id, npcWin2.Seq, BtnYes, "")
	w.Do(func() {
		if got := host.GetKV("npc_cb"); got != "" {
			t.Fatalf("stale NPC callback fired after timer despawn: %q", got)
		}
	})

	if w.Panics() != 0 {
		t.Fatalf("expected w.Panics() == 0, got %d", w.Panics())
	}
}

// 5. Bad-script `/reloadlua` rollback:
// Syntax errors and runtime init errors return file/line info to the GM,
// roll back any candidate NPCs, and leave the old NPC, timer, and `/lua ok` intact.
func TestRedTeamBadScriptReloadRollback(t *testing.T) {
	dir := t.TempDir()
	writeLuaFile(t, filepath.Join(dir, "init.lua"), `
		local npc = sa.world.spawn_npc({
			name = "稳态考官",
			sprite = 16017,
			floor = 1000,
			x = 75,
			y = 92,
			dir = 4,
		})
		npc:on_talk(function(p)
			p:alert("旧脚本NPC正常")
		end)
		sa.every(60000, function()
			local n = tonumber(sa.kv.get("tick_cnt")) or 0
			sa.kv.set("tick_cnt", tostring(n + 1))
		end)
		sa.on_command("ok", { gm_only = false }, function(p, args)
			p:sys_msg("old_ok")
		end)
	`)

	w, db, _ := setupRedTeamWorld(t, "回滚测试线", 1, script.Config{ScriptsDir: dir})
	w.GMs = map[string]bool{"badgm": true}
	host := &worldScriptHost{w: w}

	gmChar := newChar(t, db, "badgm", 1000, 76, 92)
	gmCl := &gmClient{account: "badgm"}
	w.Enter(gmChar, gmCl)
	gmID := int(gmChar.ID)
	gmCl.take()

	plChar := newChar(t, db, "tester", 1000, 76, 93)
	plCl := &fakeClient{}
	w.Enter(plChar, plCl)
	pid := int(plChar.ID)
	plCl.take()

	oldNPC, ok := findScriptNPCByName(w, 1000, "稳态考官")
	if !ok {
		t.Fatal("expected initial NPC 稳态考官")
	}

	// Verify baseline timer works using monotonic timestamps beyond the 200ms background ticker.
	base := time.Now()
	w.Do(func() {
		w.scripts.Tick(base.Add(65 * time.Second))
		if host.GetKV("tick_cnt") != "1" {
			t.Fatalf("expected tick_cnt=1 before reload, got %q", host.GetKV("tick_cnt"))
		}
	})

	// 5a: Syntax error on line 2
	writeLuaFile(t, filepath.Join(dir, "init.lua"), "-- line 1\nlocal broken = + 1\n")
	w.GmCommand(gmID, "/reloadlua")
	gmMsgs := gmCl.take()
	errCM, ok := find[*proto.ChatMsg](gmMsgs)
	if !ok || !strings.Contains(errCM.Text, "重载脚本失败") || !strings.Contains(errCM.Text, "init.lua") || !strings.Contains(errCM.Text, ":2") {
		t.Fatalf("expected /reloadlua error with init.lua:2, got %s", fmtMsgs(gmMsgs))
	}

	// Verify old NPC, old timer, and /lua ok continue working after syntax error.
	w.Talk(pid, oldNPC.id)
	if win, ok := find[*proto.NpcWindow](plCl.take()); !ok || !strings.Contains(win.Text, "旧脚本NPC正常") {
		t.Fatalf("expected old NPC to keep working after syntax error reload, got %+v ok=%v", win, ok)
	}
	w.Do(func() {
		w.players[pid].window = nil
		w.scripts.Tick(base.Add(130 * time.Second))
		if host.GetKV("tick_cnt") != "2" {
			t.Fatalf("expected old timer tick_cnt=2 after syntax error reload, got %q", host.GetKV("tick_cnt"))
		}
	})
	w.Chat(pid, "near", "/ok", 0, 3)
	if cm, ok := find[*proto.ChatMsg](plCl.take()); !ok || !strings.Contains(cm.Text, "old_ok") {
		t.Fatalf("expected /lua ok to keep working after syntax error reload, got %+v ok=%v", cm, ok)
	}

	// 5b: Runtime init error on line 3 after spawning a candidate NPC
	writeLuaFile(t, filepath.Join(dir, "init.lua"), `
		sa.world.spawn_npc({ name = "候选幽灵NPC", sprite = 16017, floor = 1000, x = 80, y = 90 })
		error("init_runtime_boom")
	`)
	w.GmCommand(gmID, "/reloadlua")
	gmMsgs = gmCl.take()
	errCM, ok = find[*proto.ChatMsg](gmMsgs)
	if !ok || !strings.Contains(errCM.Text, "重载脚本失败") || !strings.Contains(errCM.Text, "init.lua") ||
		!strings.Contains(errCM.Text, ":3") || !strings.Contains(errCM.Text, "init_runtime_boom") {
		t.Fatalf("expected /reloadlua runtime error with init.lua:3 and message, got %s", fmtMsgs(gmMsgs))
	}
	if _, leaked := findScriptNPCByName(w, 1000, "候选幽灵NPC"); leaked {
		t.Fatal("candidate NPC spawned before init error was not rolled back")
	}

	// Old NPC, old timer, and /lua ok still work.
	w.Talk(pid, oldNPC.id)
	if win, ok := find[*proto.NpcWindow](plCl.take()); !ok || !strings.Contains(win.Text, "旧脚本NPC正常") {
		t.Fatalf("expected old NPC to keep working after runtime error reload, got %+v ok=%v", win, ok)
	}
	w.Do(func() {
		w.players[pid].window = nil
		w.scripts.Tick(base.Add(195 * time.Second))
		if host.GetKV("tick_cnt") != "3" {
			t.Fatalf("expected old timer tick_cnt=3 after runtime error reload, got %q", host.GetKV("tick_cnt"))
		}
	})
	w.Chat(pid, "near", "/ok", 0, 3)
	if cm, ok := find[*proto.ChatMsg](plCl.take()); !ok || !strings.Contains(cm.Text, "old_ok") {
		t.Fatalf("expected /lua ok to keep working after runtime error reload, got %+v ok=%v", cm, ok)
	}
	if w.Panics() != 0 {
		t.Fatalf("expected w.Panics() == 0, got %d", w.Panics())
	}
}

// 6. 50x `/reloadlua` zero leak:
// 50 consecutive `/reloadlua` calls on real scripts (+ active `every` timer variant)
// must keep len(w.floors[1000]) and w.scripts.ActiveCounts() strictly invariant.
func TestRedTeam50xReloadZeroLeak(t *testing.T) {
	realScripts := filepath.Join("..", "..", "..", "scripts")
	if _, err := os.Stat(filepath.Join(realScripts, "init.lua")); err != nil {
		t.Fatalf("missing scripts directory: %v", err)
	}

	run50x := func(t *testing.T, scriptsDir string, expectedNPCs, expectedTimers int) {
		t.Helper()
		w, db, _ := setupRedTeamWorld(t, "五十次重载线", 1, script.Config{ScriptsDir: scriptsDir})
		w.GMs = map[string]bool{"reloadgm": true}
		gmChar := newChar(t, db, "reloadgm", 1000, 80, 92)
		gmCl := &gmClient{account: "reloadgm"}
		w.Enter(gmChar, gmCl)
		gmID := int(gmChar.ID)
		gmCl.take()

		var floorCount1, npcs1, timers1 int
		for i := 1; i <= 50; i++ {
			w.GmCommand(gmID, "/reloadlua")
			msgs := gmCl.take()
			if cm, ok := find[*proto.ChatMsg](msgs); !ok || !strings.Contains(cm.Text, "脚本重载成功") {
				t.Fatalf("reload #%d failed: %s", i, fmtMsgs(msgs))
			}

			var floorCount, npcs, timers, scriptNpcMapLen int
			w.Do(func() {
				floorCount = len(w.floors[1000])
				npcs, timers = w.scripts.ActiveCounts()
				scriptNpcMapLen = len(w.scriptNPCs)
			})
			if i == 1 {
				floorCount1, npcs1, timers1 = floorCount, npcs, timers
				if npcs1 != expectedNPCs || timers1 != expectedTimers {
					t.Fatalf("reload #1 unexpected counts: npcs=%d (want %d) timers=%d (want %d)",
						npcs1, expectedNPCs, timers1, expectedTimers)
				}
			} else {
				if floorCount != floorCount1 || npcs != npcs1 || timers != timers1 || scriptNpcMapLen != expectedNPCs {
					t.Fatalf("reload #%d leaked resources: floor1000=%d (want %d), npcs=%d (want %d), timers=%d (want %d), scriptNPCs=%d",
						i, floorCount, floorCount1, npcs, npcs1, timers, timers1, scriptNpcMapLen)
				}
			}
		}
		if w.Panics() != 0 {
			t.Fatalf("expected w.Panics() == 0, got %d", w.Panics())
		}
	}

	t.Run("real_scripts", func(t *testing.T) {
		run50x(t, realScripts, 2, 0)
	})

	t.Run("real_scripts_with_every_timer", func(t *testing.T) {
		tmpScripts := t.TempDir()
		copyDirTree(t, realScripts, tmpScripts)
		initPath := filepath.Join(tmpScripts, "init.lua")
		orig, err := os.ReadFile(initPath)
		if err != nil {
			t.Fatalf("read copied init.lua: %v", err)
		}
		extra := string(orig) + "\nsa.every(1000, function() end)\n"
		writeLuaFile(t, initPath, extra)
		run50x(t, tmpScripts, 2, 1)
	})
}

// 7. Multi-line isolation:
// Two independent World instances (`Line 1` and `Line 2`) both load `../../../scripts`.
// Starting monster siege on Line 1 must NOT spawn siege monsters or change siege state on Line 2.
func TestRedTeamMultiLineIsolation(t *testing.T) {
	scriptsDir := filepath.Join("..", "..", "..", "scripts")
	if _, err := os.Stat(filepath.Join(scriptsDir, "init.lua")); err != nil {
		t.Fatalf("missing scripts directory: %v", err)
	}

	w1, db1, _ := setupRedTeamWorld(t, "Line 1", 1, script.Config{ScriptsDir: scriptsDir})
	w2, db2, _ := setupRedTeamWorld(t, "Line 2", 2, script.Config{ScriptsDir: scriptsDir})
	w1.GMs = map[string]bool{"gm1": true}
	w2.GMs = map[string]bool{"gm2": true}

	gm1Char := newChar(t, db1, "gm1", 1000, 80, 92)
	gm1Cl := &gmClient{account: "gm1"}
	w1.Enter(gm1Char, gm1Cl)
	gm1ID := int(gm1Char.ID)
	gm1Cl.take()

	gm2Char := newChar(t, db2, "gm2", 1000, 80, 92)
	gm2Cl := &gmClient{account: "gm2"}
	w2.Enter(gm2Char, gm2Cl)
	gm2ID := int(gm2Char.ID)
	gm2Cl.take()

	var baseFloor2 int
	w2.Do(func() {
		baseFloor2 = len(w2.floors[1000])
	})

	// Trigger Wave 1 siege on Line 1.
	w1.Chat(gm1ID, "near", "/lua siege start now", 0, 3)

	// Line 1 must have 4 Wave 1 siege monsters and active status.
	line1Monsters := listSiegeNPCs(w1, 1000)
	if len(line1Monsters) != 4 {
		t.Fatalf("expected 4 Wave 1 siege monsters on Line 1, got %d (%+v)", len(line1Monsters), line1Monsters)
	}
	gm1Cl.take()
	w1.Chat(gm1ID, "near", "/lua siege status", 0, 3)
	if cm, ok := find[*proto.ChatMsg](gm1Cl.take()); !ok || !strings.Contains(cm.Text, "进行中") {
		t.Fatalf("expected Line 1 siege status active, got %+v ok=%v", cm, ok)
	}

	// Line 2 must remain completely isolated: 0 siege monsters, unchanged floor count, no broadcast, idle status.
	line2Monsters := listSiegeNPCs(w2, 1000)
	if len(line2Monsters) != 0 {
		t.Fatalf("expected 0 siege monsters on Line 2, got %d (%+v)", len(line2Monsters), line2Monsters)
	}
	w2.Do(func() {
		if len(w2.floors[1000]) != baseFloor2 {
			t.Fatalf("Line 2 floor 1000 entity count changed: got %d want %d", len(w2.floors[1000]), baseFloor2)
		}
		if len(w2.scriptNPCs) != 2 {
			t.Fatalf("Line 2 expected only 2 base script NPCs, got %d", len(w2.scriptNPCs))
		}
	})
	if msgs2 := gm2Cl.take(); len(msgs2) != 0 {
		t.Fatalf("Line 2 GM unexpectedly received messages from Line 1 siege: %s", fmtMsgs(msgs2))
	}

	w2.Chat(gm2ID, "near", "/lua siege status", 0, 3)
	if cm, ok := find[*proto.ChatMsg](gm2Cl.take()); !ok || !strings.Contains(cm.Text, "空闲") {
		t.Fatalf("expected Line 2 siege status idle, got %+v ok=%v", cm, ok)
	}

	if w1.Panics() != 0 || w2.Panics() != 0 {
		t.Fatalf("expected 0 panics on both lines, got w1=%d w2=%d", w1.Panics(), w2.Panics())
	}
}
