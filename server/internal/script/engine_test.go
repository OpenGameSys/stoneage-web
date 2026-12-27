package script

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	rt "github.com/arnodel/golua/runtime"
)

type mockHost struct {
	lineName      string
	announces     []string
	players       map[int]*PlayerSnapshot
	sysMsgs       map[int][]string
	kv            map[string]string
	charData      map[int]map[string]string
	npcs          map[int]NpcSpec
	nextNpcID     int
	npcInBattle   map[int]bool
	npcSays       map[int][]string
	windows       []WindowSpec
	lastWinChar   int
	sendWinErr    error
	battleErr     error
	lastBattle    BattleSpec
	lastBattleEnd func(result string, survivorIDs []int)
	freeTileOK    bool
	freeX, freeY  int
	warps         [][5]int
	heals         []int
	goldDeltas    map[int]int
	expAdded      map[int]int
	fameDeltas    map[int]int
	itemsGiven    map[int]map[int]int
	petsGiven     map[int][][2]int
	consumed      [][3]int
}

func newMockHost() *mockHost {
	return &mockHost{
		lineName:    "TestLine-1",
		players:     make(map[int]*PlayerSnapshot),
		sysMsgs:     make(map[int][]string),
		kv:          make(map[string]string),
		charData:    make(map[int]map[string]string),
		npcs:        make(map[int]NpcSpec),
		nextNpcID:   3_000_000,
		npcInBattle: make(map[int]bool),
		npcSays:     make(map[int][]string),
		goldDeltas:  make(map[int]int),
		expAdded:    make(map[int]int),
		fameDeltas:  make(map[int]int),
		itemsGiven:  make(map[int]map[int]int),
		petsGiven:   make(map[int][][2]int),
		freeTileOK:  true,
		freeX:       80,
		freeY:       90,
	}
}

func (m *mockHost) addPlayer(s PlayerSnapshot) {
	cp := s
	m.players[s.CharID] = &cp
}

func (m *mockHost) LineName() string { return m.lineName }
func (m *mockHost) Announce(text string, color int) {
	m.announces = append(m.announces, fmt.Sprintf("%d:%s", color, text))
}
func (m *mockHost) OnlinePlayerIDs() []int {
	ids := make([]int, 0, len(m.players))
	for id := range m.players {
		ids = append(ids, id)
	}
	return ids
}
func (m *mockHost) FindPlayer(nameOrID string) (int, bool) {
	for id, p := range m.players {
		if p.Name == nameOrID || fmt.Sprintf("%d", id) == nameOrID {
			return id, true
		}
	}
	return 0, false
}
func (m *mockHost) FindFreeTile(floor, x, y, radius int) (int, int, bool) {
	if !m.freeTileOK {
		return 0, 0, false
	}
	return m.freeX, m.freeY, true
}
func (m *mockHost) PlayerExists(charID int) bool {
	_, ok := m.players[charID]
	return ok
}
func (m *mockHost) PlayerSnapshot(charID int) (PlayerSnapshot, bool) {
	p, ok := m.players[charID]
	if !ok {
		return PlayerSnapshot{}, false
	}
	return *p, true
}
func (m *mockHost) SysMsg(charID int, text string, color int) {
	m.sysMsgs[charID] = append(m.sysMsgs[charID], fmt.Sprintf("%d:%s", color, text))
}
func (m *mockHost) Warp(charID, floor, x, y, dir int) bool {
	p, ok := m.players[charID]
	if !ok {
		return false
	}
	p.Floor, p.X, p.Y, p.Dir = floor, x, y, dir
	m.warps = append(m.warps, [5]int{charID, floor, x, y, dir})
	return true
}
func (m *mockHost) Heal(charID int) bool {
	if !m.PlayerExists(charID) {
		return false
	}
	m.heals = append(m.heals, charID)
	return true
}
func (m *mockHost) AddGold(charID, delta int) bool {
	p, ok := m.players[charID]
	if !ok {
		return false
	}
	if p.Gold+delta < 0 {
		return false
	}
	p.Gold += delta
	m.goldDeltas[charID] += delta
	return true
}
func (m *mockHost) AddExp(charID, amount int) int {
	if !m.PlayerExists(charID) || amount <= 0 {
		return 0
	}
	m.expAdded[charID] += amount
	return 1
}
func (m *mockHost) AddFame(charID, delta int) bool {
	p, ok := m.players[charID]
	if !ok {
		return false
	}
	p.Fame += delta
	m.fameDeltas[charID] += delta
	return true
}
func (m *mockHost) GiveItem(charID, itemID, count int) int {
	if !m.PlayerExists(charID) || count <= 0 {
		return 0
	}
	if m.itemsGiven[charID] == nil {
		m.itemsGiven[charID] = make(map[int]int)
	}
	m.itemsGiven[charID][itemID] += count
	return count
}
func (m *mockHost) HasItem(charID, itemID, count int) bool {
	if count <= 0 {
		return false
	}
	return m.itemsGiven[charID][itemID] >= count
}
func (m *mockHost) TakeItem(charID, itemID, count int) bool {
	if !m.HasItem(charID, itemID, count) {
		return false
	}
	m.itemsGiven[charID][itemID] -= count
	return true
}
func (m *mockHost) ConsumeSlot(charID, slot, count int) bool {
	if !m.PlayerExists(charID) || count <= 0 || slot < 0 {
		return false
	}
	m.consumed = append(m.consumed, [3]int{charID, slot, count})
	return true
}
func (m *mockHost) GivePet(charID, enemyID, level int) bool {
	if !m.PlayerExists(charID) || enemyID <= 0 {
		return false
	}
	m.petsGiven[charID] = append(m.petsGiven[charID], [2]int{enemyID, level})
	return true
}
func (m *mockHost) GetCharData(charID int, key string) string {
	if m.charData[charID] == nil {
		return ""
	}
	return m.charData[charID][key]
}
func (m *mockHost) SetCharData(charID int, key, val string) {
	if m.charData[charID] == nil {
		m.charData[charID] = make(map[string]string)
	}
	if val == "" {
		delete(m.charData[charID], key)
		return
	}
	m.charData[charID][key] = val
}
func (m *mockHost) SendWindow(charID int, spec WindowSpec) error {
	if m.sendWinErr != nil {
		return m.sendWinErr
	}
	m.lastWinChar = charID
	m.windows = append(m.windows, spec)
	return nil
}
func (m *mockHost) StartBattle(charID int, spec BattleSpec, onEnd func(result string, survivorIDs []int)) error {
	if m.battleErr != nil {
		return m.battleErr
	}
	m.lastBattle = spec
	m.lastBattleEnd = onEnd
	return nil
}
func (m *mockHost) SpawnNPC(spec NpcSpec) (int, error) {
	if spec.Floor <= 0 {
		return 0, fmt.Errorf("invalid floor %d", spec.Floor)
	}
	id := m.nextNpcID
	m.nextNpcID++
	m.npcs[id] = spec
	return id, nil
}
func (m *mockHost) DespawnNPC(npcID int) {
	delete(m.npcs, npcID)
}
func (m *mockHost) MoveNPC(npcID, floor, x, y, dir int) bool {
	spec, ok := m.npcs[npcID]
	if !ok {
		return false
	}
	spec.Floor, spec.X, spec.Y, spec.Dir = floor, x, y, dir
	m.npcs[npcID] = spec
	return true
}
func (m *mockHost) StepNPC(npcID, dir int) bool {
	spec, ok := m.npcs[npcID]
	if !ok || dir < 0 || dir > 7 || m.npcInBattle[npcID] {
		return false
	}
	var mv = [8][2]int{{-1, 1}, {-1, 0}, {-1, -1}, {0, -1}, {1, -1}, {1, 0}, {1, 1}, {0, 1}}
	spec.X += mv[dir][0]
	spec.Y += mv[dir][1]
	spec.Dir = dir
	m.npcs[npcID] = spec
	return true
}
func (m *mockHost) TurnNPC(npcID, dir int) bool {
	spec, ok := m.npcs[npcID]
	if !ok || dir < 0 || dir > 7 || m.npcInBattle[npcID] {
		return false
	}
	spec.Dir = dir
	m.npcs[npcID] = spec
	return true
}
func (m *mockHost) RoamNPC(npcID, anchorX, anchorY, radius int) bool {
	return m.StepNPC(npcID, 4)
}
func (m *mockHost) NpcSay(npcID int, text string) {
	m.npcSays[npcID] = append(m.npcSays[npcID], text)
}
func (m *mockHost) NpcPos(npcID int) (NpcPos, bool) {
	spec, ok := m.npcs[npcID]
	if !ok {
		return NpcPos{}, false
	}
	return NpcPos{Floor: spec.Floor, X: spec.X, Y: spec.Y, Dir: spec.Dir}, true
}
func (m *mockHost) NpcInBattle(npcID int) bool {
	return m.npcInBattle[npcID]
}
func (m *mockHost) GetKV(key string) string {
	return m.kv[key]
}
func (m *mockHost) SetKV(key, val string) {
	if val == "" {
		delete(m.kv, key)
		return
	}
	m.kv[key] = val
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func newTestEngine(t *testing.T, dir string, host Host, mods ...func(*Config)) Engine {
	t.Helper()
	var buf bytes.Buffer
	cfg := Config{
		ScriptsDir: dir,
		Log:        slog.New(slog.NewTextHandler(&buf, nil)),
	}
	for _, fn := range mods {
		fn(&cfg)
	}
	eng, err := NewEngine(cfg, host)
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	t.Cleanup(func() { eng.Close() })
	return eng
}

func TestNewEngineValidation(t *testing.T) {
	if _, err := NewEngine(Config{ScriptsDir: ""}, newMockHost()); !errors.Is(err, ErrDisabled) {
		t.Fatalf("expected ErrDisabled, got %v", err)
	}
	if _, err := NewEngine(Config{ScriptsDir: t.TempDir()}, nil); err == nil {
		t.Fatal("expected error for nil host")
	}

	dir := t.TempDir()
	eng := newTestEngine(t, dir, newMockHost())
	if err := eng.Load(); err == nil {
		t.Fatal("expected error when init.lua missing")
	}
	eng.Close()
	if err := eng.Load(); !errors.Is(err, ErrDisabled) {
		t.Fatalf("expected ErrDisabled after Close, got %v", err)
	}
	if _, err := eng.Reload(); !errors.Is(err, ErrDisabled) {
		t.Fatalf("expected ErrDisabled on Reload after Close, got %v", err)
	}
	npcs, timers := eng.ActiveCounts()
	if npcs != 0 || timers != 0 {
		t.Fatalf("expected (0,0) after Close, got (%d,%d)", npcs, timers)
	}
}

func TestSandboxWhitelistAndStdlibs(t *testing.T) {
	dir := t.TempDir()
	host := newMockHost()
	writeTestFile(t, filepath.Join(dir, "init.lua"), `
		local forbidden = { "io", "os", "debug", "go", "package", "dofile", "loadfile", "load", "collectgarbage" }
		for _, k in ipairs(forbidden) do
			assert(_G[k] == nil, "expected nil global: " .. k)
		end
		assert(type(math.floor) == "function")
		assert(type(string.format) == "function")
		assert(type(table.insert) == "function")
		assert(type(utf8.len) == "function")
		assert(type(coroutine.create) == "function")
		assert(type(coroutine.resume) == "function")
		assert(type(coroutine.yield) == "function")
		assert(type(coroutine.status) == "function")
		assert(sa.now() > 0)
		assert(sa.clock_ms() > 0)
		sa.log.info("sandbox ok")
		sa.log.warn("warn test")
		sa.log.error("error test")
	`)

	eng := newTestEngine(t, dir, host)
	if err := eng.Load(); err != nil {
		t.Fatalf("Load failed: %v", err)
	}
}

func TestRequireSecurityAndCaching(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	writeTestFile(t, filepath.Join(outside, "secret.lua"), `return { secret = true }`)
	writeTestFile(t, filepath.Join(dir, "api.meta.lua"), `---@meta`)
	writeTestFile(t, filepath.Join(dir, "sub", "helper.lua"), `
		local M = { calls = 0 }
		function M.ping()
			M.calls = M.calls + 1
			return M.calls
		end
		return M
	`)
	writeTestFile(t, filepath.Join(dir, "pkg", "init.lua"), `return { name = "pkg" }`)
	writeTestFile(t, filepath.Join(dir, "cyc_a.lua"), `return require("cyc_b")`)
	writeTestFile(t, filepath.Join(dir, "cyc_b.lua"), `return require("cyc_a")`)

	// Symlink escape inside ScriptsDir pointing outside
	symPath := filepath.Join(dir, "escape.lua")
	if err := os.Symlink(filepath.Join(outside, "secret.lua"), symPath); err != nil {
		t.Logf("symlink skipped: %v", err)
	}

	writeTestFile(t, filepath.Join(dir, "init.lua"), `
		local h1 = require("sub.helper")
		local h2 = require("sub.helper")
		assert(h1 == h2)
		assert(h1.ping() == 1)
		assert(h2.ping() == 2)
		local p = require("pkg")
		assert(p.name == "pkg")

		local bad = {
			"",
			"../../config",
			"../secret",
			"sub\\helper",
			"sub/helper",
			"/etc/passwd",
			".dot",
			"dot.",
			"a..b",
			"api.meta",
			"api.meta.lua",
			"escape",
			"missing_mod",
			"cyc_a",
		}
		for _, m in ipairs(bad) do
			local ok, err = pcall(require, m)
			assert(not ok, "expected require to fail for: " .. m)
			assert(not string.find(tostring(err), "`+strings.ReplaceAll(dir, `\`, `/`)+`", 1, true), "leaked host path in error: " .. tostring(err))
		end
	`)

	host := newMockHost()
	eng := newTestEngine(t, dir, host)
	stats, err := func() (ReloadStats, error) {
		if err := eng.Load(); err != nil {
			return ReloadStats{}, err
		}
		return eng.Reload()
	}()
	if err != nil {
		t.Fatalf("Load/Reload failed: %v", err)
	}
	// sub.helper + pkg = 2 cached modules (cyc_a/cyc_b failed before caching)
	if stats.Modules != 2 {
		t.Fatalf("expected 2 cached modules, got %d", stats.Modules)
	}
}

func TestCPUAndMemoryQuotaHardStops(t *testing.T) {
	t.Run("cpu_loop_on_init", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "init.lua"), `while true do end`)
		eng := newTestEngine(t, dir, newMockHost(), func(c *Config) {
			c.CPULimit = 20_000
		})
		err := eng.Load()
		if !errors.Is(err, ErrQuota) {
			t.Fatalf("expected ErrQuota, got %v", err)
		}
	})

	t.Run("cpu_loop_in_callback_keeps_engine_alive", func(t *testing.T) {
		dir := t.TempDir()
		host := newMockHost()
		host.addPlayer(PlayerSnapshot{CharID: 1, Name: "Hero", IsGM: true})
		writeTestFile(t, filepath.Join(dir, "init.lua"), `
			sa.on_command("spin", function(p, args)
				while true do end
			end)
			sa.on_command("ok", function(p, args)
				p:sys_msg("alive:" .. args)
			end)
		`)
		eng := newTestEngine(t, dir, host, func(c *Config) {
			c.CPULimit = 20_000
		})
		if err := eng.Load(); err != nil {
			t.Fatalf("Load: %v", err)
		}
		handled, errMsg := eng.OnCommand(1, true, "spin", "")
		if !handled || errMsg == "" {
			t.Fatalf("expected spin to be handled with quota error, got handled=%v err=%q", handled, errMsg)
		}
		handled, errMsg = eng.OnCommand(1, true, "ok", "ping")
		if !handled || errMsg != "" {
			t.Fatalf("expected ok command to succeed after quota abort, got handled=%v err=%q", handled, errMsg)
		}
		if len(host.sysMsgs[1]) != 1 || host.sysMsgs[1][0] != "4:alive:ping" {
			t.Fatalf("unexpected sysMsgs: %+v", host.sysMsgs[1])
		}
	})

	t.Run("memory_bomb_string_and_table", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "init.lua"), `
			local s = "a"
			for i = 1, 30 do
				s = s .. s
			end
		`)
		eng := newTestEngine(t, dir, newMockHost(), func(c *Config) {
			c.MemLimitMB = 1
		})
		err := eng.Load()
		if !errors.Is(err, ErrQuota) {
			t.Fatalf("expected ErrQuota for string memory bomb, got %v", err)
		}

		writeTestFile(t, filepath.Join(dir, "init.lua"), `
			local t = {}
			for i = 1, 200000 do
				t[i] = { i, i + 1, i + 2 }
			end
		`)
		eng2 := newTestEngine(t, dir, newMockHost(), func(c *Config) {
			c.MemLimitMB = 1
		})
		err = eng2.Load()
		if !errors.Is(err, ErrQuota) {
			t.Fatalf("expected ErrQuota for table memory bomb, got %v", err)
		}
	})
}

func TestStalePlayerAndNpcHandles(t *testing.T) {
	dir := t.TempDir()
	host := newMockHost()
	host.addPlayer(PlayerSnapshot{CharID: 7, Name: "Alice", Account: "acc7", IsGM: false, Level: 12, Trans: 1, Gold: 500, Fame: 25, Floor: 1000, X: 75, Y: 92, Dir: 4})

	writeTestFile(t, filepath.Join(dir, "init.lua"), `
		local saved_p = nil
		local npc = sa.world.spawn_npc({ name = "Guard", sprite = 16207, floor = 1000, x = 75, y = 92, dir = 2 })
		assert(npc:is_valid())
		local f, x, y, d = npc:pos()
		assert(f == 1000 and x == 75 and y == 92 and d == 2)
		npc:say("hi")
		assert(npc:move(1000, 76, 93, 4))
		assert(npc:in_battle() == false)

		sa.on("login", function(p)
			saved_p = p
			assert(p:is_online() == true)
			assert(p:id() == 7)
			assert(p:name() == "Alice")
			assert(p:account() == "acc7")
			assert(p:is_gm() == false)
			assert(p:level() == 12)
			assert(p:trans() == 1)
			assert(p:gold() == 500)
			assert(p:fame() == 25)
			local pf, px, py, pd = p:pos()
			assert(pf == 1000 and px == 75 and py == 92 and pd == 4)
		end)

		sa.on_command("check_stale", { gm_only = false }, function(p, args)
			-- saved_p should now be offline
			assert(saved_p:is_online() == false)
			assert(saved_p:id() == nil)
			assert(saved_p:name() == nil)
			assert(saved_p:level() == nil)
			assert(saved_p:pos() == nil)
			assert(saved_p:is_gm() == false)
			assert(saved_p:in_battle() == false)
			assert(saved_p:warp(1000, 1, 1) == false)
			assert(saved_p:heal() == false)
			assert(saved_p:add_gold(10) == false)
			assert(saved_p:add_exp(10) == nil)
			assert(saved_p:add_fame(10) == false)
			assert(saved_p:give_item(1234, 1) == nil)
			assert(saved_p:has_item(1234, 1) == false)
			assert(saved_p:take_item(1234, 1) == false)
			assert(saved_p:consume_slot(1, 1) == false)
			assert(saved_p:give_pet(9, 1) == false)
			assert(saved_p:get_data("k") == nil)
			assert(saved_p:set_data("k", "v") == nil)
			assert(saved_p:sys_msg("hi") == nil)
			assert(saved_p:alert("hi") == false)
			assert(saved_p:confirm("hi", function() end) == false)
			assert(saved_p:select("hi", {"a"}, function() end) == false)
			assert(saved_p:input("hi", function() end) == false)
			assert(saved_p:start_battle({ enemies = { { id = 9 } } }, function() end) == false)

			-- Despawn NPC and test stale NpcHandle
			assert(npc:despawn() == true)
			assert(npc:is_valid() == false)
			assert(npc:in_battle() == false)
			local v, err = npc:say("ghost")
			assert(v == nil and err == "stale npc handle")
			local v2, err2 = npc:pos()
			assert(v2 == nil and err2 == "stale npc handle")
			local v3, err3 = npc:move(1000, 1, 1)
			assert(v3 == nil and err3 == "stale npc handle")
			local v4, err4 = npc:id()
			assert(v4 == nil and err4 == "stale npc handle")
			local v5, err5 = npc:despawn()
			assert(v5 == nil and err5 == "stale npc handle")
			local v6, err6 = npc:on_talk(function() end)
			assert(v6 == nil and err6 == "stale npc handle")
			p:sys_msg("stale_ok")
		end)
	`)

	eng := newTestEngine(t, dir, host)
	if err := eng.Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	eng.OnLogin(7)

	// Player 7 logs out; Player 8 runs check_stale
	delete(host.players, 7)
	host.addPlayer(PlayerSnapshot{CharID: 8, Name: "Bob"})

	handled, errMsg := eng.OnCommand(8, false, "check_stale", "")
	if !handled || errMsg != "" {
		t.Fatalf("check_stale failed: handled=%v err=%q", handled, errMsg)
	}
	if len(host.sysMsgs[8]) != 1 || host.sysMsgs[8][0] != "4:stale_ok" {
		t.Fatalf("expected stale_ok, got %+v", host.sysMsgs[8])
	}

	// Verify old generation NpcHandle becomes invalid across Reload
	writeTestFile(t, filepath.Join(dir, "init.lua"), `
		local n = sa.world.spawn_npc({ name = "Fresh", sprite = 16017, floor = 1000, x = 80, y = 90 })
		assert(n:is_valid())
	`)
	if _, err := eng.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	impl := eng.(*engine)
	var activeNpcID int
	for id := range impl.vm.reg.npcs {
		activeNpcID = id
	}
	oldHandle := &npcHandle{eng: impl, reg: impl.vm.reg, npcID: activeNpcID, gen: impl.vm.reg.gen}
	if !oldHandle.isValid() {
		t.Fatal("expected current handle valid")
	}
	if _, err := eng.Reload(); err != nil {
		t.Fatalf("second Reload: %v", err)
	}
	if oldHandle.isValid() {
		t.Fatal("expected old handle invalid after Reload")
	}
}

func TestReloadRollbackAnd100xInvariance(t *testing.T) {
	dir := t.TempDir()
	host := newMockHost()
	host.addPlayer(PlayerSnapshot{CharID: 1, Name: "Tester", IsGM: true})

	goodScript := `
		local helper = require("mod")
		local n1 = sa.world.spawn_npc({ name = "NPC1", sprite = 16017, floor = 1000, x = 75, y = 92 })
		local n2 = sa.world.spawn_npc({ name = "NPC2", sprite = 16021, floor = 1000, x = 92, y = 98 })
		local id1 = sa.after(500, function() end)
		local id2 = sa.every(1000, function() end)
		local id3 = sa.every(2000, function() end)
		assert(id1 > 0 and id2 > 0 and id3 > 0)
		sa.on_unload(function()
			sa.kv.set("unloaded", (sa.kv.get("unloaded") or "") .. "x")
		end)
		sa.on_command("ping", function(p)
			p:sys_msg(helper.msg)
		end)
	`
	writeTestFile(t, filepath.Join(dir, "mod.lua"), `return { msg = "good_v1" }`)
	writeTestFile(t, filepath.Join(dir, "init.lua"), goodScript)

	eng := newTestEngine(t, dir, host)
	if err := eng.Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	npcs, timers := eng.ActiveCounts()
	if npcs != 2 || timers != 3 || len(host.npcs) != 2 {
		t.Fatalf("initial counts=(%d,%d) host=%d", npcs, timers, len(host.npcs))
	}

	// Bad script: spawns 1 candidate NPC then fails -> must rollback candidate NPC and preserve old VM!
	writeTestFile(t, filepath.Join(dir, "init.lua"), `
		sa.world.spawn_npc({ name = "TempCand", sprite = 16017, floor = 1000, x = 70, y = 90 })
		error("boom in init")
	`)
	if _, err := eng.Reload(); err == nil || !strings.Contains(err.Error(), "boom in init") {
		t.Fatalf("expected boom error, got %v", err)
	}
	if host.GetKV("unloaded") != "" {
		t.Fatal("on_unload must NOT run on failed reload")
	}
	npcs, timers = eng.ActiveCounts()
	if npcs != 2 || timers != 3 || len(host.npcs) != 2 {
		t.Fatalf("rollback leaked entities: counts=(%d,%d) host=%d", npcs, timers, len(host.npcs))
	}
	for _, spec := range host.npcs {
		if spec.Name == "TempCand" {
			t.Fatal("candidate NPC was not rolled back")
		}
	}
	if handled, errMsg := eng.OnCommand(1, true, "ping", ""); !handled || errMsg != "" {
		t.Fatalf("old VM stopped working after failed reload: %v %q", handled, errMsg)
	}

	// Restore good script and run 100 consecutive Reload() invariance checks.
	writeTestFile(t, filepath.Join(dir, "init.lua"), goodScript)
	for i := 1; i <= 100; i++ {
		stats, err := eng.Reload()
		if err != nil {
			t.Fatalf("Reload #%d failed: %v", i, err)
		}
		n, tm := eng.ActiveCounts()
		if n != 2 || tm != 3 || len(host.npcs) != 2 || stats.DynamicNPC != 2 || stats.Timers != 3 || stats.Modules != 1 {
			t.Fatalf("Reload #%d invariance violated: counts=(%d,%d) host=%d stats=%+v", i, n, tm, len(host.npcs), stats)
		}
	}
	if got := len(host.GetKV("unloaded")); got != 100 {
		t.Fatalf("expected 100 on_unload invocations, got %d", got)
	}
}

func TestTimersHooksWindowsBattlesAndData(t *testing.T) {
	dir := t.TempDir()
	host := newMockHost()
	host.addPlayer(PlayerSnapshot{CharID: 10, Name: "Hero", Account: "a10", IsGM: false, Level: 5, Gold: 100})
	host.addPlayer(PlayerSnapshot{CharID: 11, Name: "GM", Account: "gm1", IsGM: true, Level: 99})

	writeTestFile(t, filepath.Join(dir, "init.lua"), `
		local npc = sa.world.spawn_npc({ name = "Examiner", sprite = 16033, floor = 1000, x = 75, y = 92 })

		sa.kv.set("k1", "val1")
		assert(sa.kv.get("k1") == "val1")
		sa.kv.set("k1", 42)
		assert(sa.kv.get("k1") == "42")
		sa.kv.set("k1", nil)
		assert(sa.kv.get("k1") == nil)

		local ticks = 0
		local every_id = sa.every(100, function()
			ticks = ticks + 1
			sa.kv.set("every_ticks", ticks)
			if ticks >= 3 then
				sa.cancel_timer(sa.kv.get("every_id_num") + 0)
			end
		end)
		sa.kv.set("every_id_num", every_id)

		sa.after(50, function()
			sa.kv.set("after_fired", "yes")
		end)

		sa.on("login", function(p)
			p:set_data("seen", "1")
			assert(p:get_data("seen") == "1")
			p:set_data("seen", nil)
			assert(p:get_data("seen") == nil)
			p:set_data("login_ok", "yes")
		end)
		sa.on("logout", function(p)
			sa.kv.set("last_logout", p:id())
		end)
		sa.on("level_up", function(p, new_lv, old_lv)
			sa.kv.set("lvl_evt", string.format("%d:%d->%d", p:id(), old_lv, new_lv))
		end)
		sa.on("battle_end", function(p, res, npc_id)
			sa.kv.set("battle_evt", string.format("%s:%s", res, tostring(npc_id)))
		end)

		sa.on_item(1234, function(p, slot, target)
			p:consume_slot(slot, 1)
			p:heal()
			p:add_gold(50)
			p:add_exp(200)
			p:add_fame(5)
			p:give_item(1500, 2)
			assert(p:has_item(1500, 2))
			assert(p:take_item(1500, 1))
			assert(p:give_pet(9, 5))
			p:warp(1000, 80, 90, 2)
			return true
		end)

		npc:on_talk(function(p)
			p:select("Quiz Title", {"Opt A", "Opt B"}, function(idx, label)
				if not idx then
					sa.kv.set("sel", "canceled")
					return
				end
				sa.kv.set("sel", idx .. ":" .. label)
				p:input("Answer?", { wide = true }, function(txt)
					if txt == nil then
						sa.kv.set("inp", "canceled")
						return
					end
					sa.kv.set("inp", txt)
					p:confirm("Sure?", function(yes)
						sa.kv.set("conf", tostring(yes))
						p:alert("Done!", function()
							sa.kv.set("alert_ok", "1")
						end)
					end)
				end)
			end)
		end)

		sa.on_command("gm_only_cmd", { desc = "secret" }, function(p, args)
			p:sys_msg("gm:" .. args)
		end)
		sa.on_command("pub_cmd", { desc = "public", gm_only = false }, function(p, args)
			local fx, fy = sa.world.find_free_tile(1000, 75, 92, 3)
			local found = sa.world.find_player(p:id())
			assert(found and found:name() == p:name())
			assert(#sa.world.online_players() >= 1)
			assert(sa.world.line_name() == "TestLine-1")
			sa.world.announce("hello:" .. fx .. "," .. fy)
			p:start_battle({ enemies = { { id = 9 }, { id = 10, level = 20 } }, npc = npc }, function(res, survivors)
				sa.kv.set("cb_res", res .. ":" .. #survivors)
			end)
		end)
	`)

	eng := newTestEngine(t, dir, host)
	if err := eng.Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}

	// Timers
	t0 := time.Now()
	eng.Tick(t0.Add(60 * time.Millisecond))
	if host.GetKV("after_fired") != "yes" {
		t.Fatal("expected after timer to fire")
	}
	eng.Tick(t0.Add(110 * time.Millisecond))
	eng.Tick(t0.Add(220 * time.Millisecond))
	eng.Tick(t0.Add(330 * time.Millisecond))
	eng.Tick(t0.Add(440 * time.Millisecond))
	if host.GetKV("every_ticks") != "3" {
		t.Fatalf("expected every_ticks=3, got %q", host.GetKV("every_ticks"))
	}
	_, timers := eng.ActiveCounts()
	if timers != 0 {
		t.Fatalf("expected 0 active timers after cancel, got %d", timers)
	}

	// Events: login, level_up, battle_end, item_use
	eng.OnLogin(10)
	if host.GetCharData(10, "login_ok") != "yes" {
		t.Fatal("login hook failed")
	}
	eng.OnLevelUp(10, 5, 6)
	if host.GetKV("lvl_evt") != "10:5->6" {
		t.Fatalf("unexpected lvl_evt: %q", host.GetKV("lvl_evt"))
	}
	eng.OnBattleEnd(10, "win", 0)
	if host.GetKV("battle_evt") != "win:nil" {
		t.Fatalf("unexpected battle_evt: %q", host.GetKV("battle_evt"))
	}
	eng.OnBattleEnd(10, "lose", 3_000_000)
	if host.GetKV("battle_evt") != "lose:3000000" {
		t.Fatalf("unexpected battle_evt with npc: %q", host.GetKV("battle_evt"))
	}

	if !eng.HasItemHook(1234) || eng.HasItemHook(9999) {
		t.Fatal("HasItemHook mismatch")
	}
	if !eng.OnItemUse(10, 6, 1234, 0) {
		t.Fatal("expected item 1234 handled")
	}
	if eng.OnItemUse(10, 6, 9999, 0) {
		t.Fatal("expected unhandled item 9999 to return false")
	}

	// Commands visibility & execution
	pubCmds := eng.Commands(false)
	if len(pubCmds) != 1 || pubCmds[0].Name != "pub_cmd" {
		t.Fatalf("unexpected non-GM commands: %+v", pubCmds)
	}
	gmCmds := eng.Commands(true)
	if len(gmCmds) != 2 || gmCmds[0].Name != "gm_only_cmd" || gmCmds[1].Name != "pub_cmd" {
		t.Fatalf("unexpected GM commands order: %+v", gmCmds)
	}
	handled, errMsg := eng.OnCommand(10, false, "gm_only_cmd", "")
	if !handled || errMsg == "" {
		t.Fatal("expected permission error for non-GM on gm_only_cmd")
	}
	handled, errMsg = eng.OnCommand(11, true, "gm_only_cmd", "hello")
	if !handled || errMsg != "" {
		t.Fatalf("GM command failed: %v %q", handled, errMsg)
	}
	handled, errMsg = eng.OnCommand(10, false, "pub_cmd", "")
	if !handled || errMsg != "" {
		t.Fatalf("pub_cmd failed: %v %q", handled, errMsg)
	}
	if host.lastBattleEnd == nil {
		t.Fatal("expected StartBattle onEnd callback")
	}
	// Empty survivors must be {} (len 0), not nil!
	host.lastBattleEnd("win", nil)
	if host.GetKV("cb_res") != "win:0" {
		t.Fatalf("unexpected cb_res: %q", host.GetKV("cb_res"))
	}
	host.lastBattleEnd("win", []int{10})
	if host.GetKV("cb_res") != "win:1" {
		t.Fatalf("unexpected cb_res with survivor: %q", host.GetKV("cb_res"))
	}

	// NPC talk -> chained windows: select -> input(wide) -> confirm -> alert
	var npcID int
	for id := range host.npcs {
		npcID = id
	}
	eng.OnNpcTalk(10, npcID)
	if len(host.windows) == 0 {
		t.Fatal("expected select window")
	}
	w1 := host.windows[len(host.windows)-1]
	if w1.Kind != WindowSelect || w1.NpcID != npcID {
		t.Fatalf("unexpected w1: %+v", w1)
	}
	eng.OnWindowReply(10, w1.Token, WindowReply{Choice: 2})
	if host.GetKV("sel") != "2:Opt B" {
		t.Fatalf("unexpected sel: %q", host.GetKV("sel"))
	}

	w2 := host.windows[len(host.windows)-1]
	if w2.Kind != WindowInput || !w2.Wide || w2.NpcID != npcID {
		t.Fatalf("unexpected w2: %+v", w2)
	}
	eng.OnWindowReply(10, w2.Token, WindowReply{Data: "42"})
	if host.GetKV("inp") != "42" {
		t.Fatalf("unexpected inp: %q", host.GetKV("inp"))
	}

	w3 := host.windows[len(host.windows)-1]
	if w3.Kind != WindowConfirm {
		t.Fatalf("unexpected w3: %+v", w3)
	}
	eng.OnWindowReply(10, w3.Token, WindowReply{Canceled: false})
	if host.GetKV("conf") != "true" {
		t.Fatalf("unexpected conf: %q", host.GetKV("conf"))
	}

	w4 := host.windows[len(host.windows)-1]
	if w4.Kind != WindowAlert {
		t.Fatalf("unexpected w4: %+v", w4)
	}
	eng.OnWindowReply(10, w4.Token, WindowReply{})
	if host.GetKV("alert_ok") != "1" {
		t.Fatalf("unexpected alert_ok: %q", host.GetKV("alert_ok"))
	}

	// Superseding window + logout cleanup
	eng.OnNpcTalk(10, npcID)
	oldTok := host.windows[len(host.windows)-1].Token
	eng.OnNpcTalk(10, npcID)
	newTok := host.windows[len(host.windows)-1].Token
	if oldTok == newTok {
		t.Fatal("expected distinct tokens")
	}
	// Reply to superseded oldTok must be ignored
	host.SetKV("sel", "")
	eng.OnWindowReply(10, oldTok, WindowReply{Choice: 1})
	if host.GetKV("sel") != "" {
		t.Fatal("superseded window token should be ignored")
	}
	// Logout clears pending newTok
	eng.OnLogout(10)
	if host.GetKV("last_logout") != "10" {
		t.Fatalf("unexpected last_logout: %q", host.GetKV("last_logout"))
	}
	eng.OnWindowReply(10, newTok, WindowReply{Choice: 1})
	if host.GetKV("sel") != "" {
		t.Fatal("window token after logout should be ignored")
	}
}

func TestEdgeCasesAndErrorPaths(t *testing.T) {
	// ScriptsDir pointing to a regular file instead of directory
	tmpDir := t.TempDir()
	notADir := filepath.Join(tmpDir, "file.txt")
	writeTestFile(t, notADir, "hello")
	engBadDir, err := NewEngine(Config{ScriptsDir: notADir}, newMockHost())
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	if err := engBadDir.Load(); err == nil {
		t.Fatal("expected Load error when ScriptsDir is a file")
	}
	engBadDir.Close()

	// Invalid EntryFile paths
	for _, entry := range []string{"../x.lua", "/etc/passwd", "api.meta.lua", "dir"} {
		d := t.TempDir()
		_ = os.MkdirAll(filepath.Join(d, "dir"), 0o755)
		e, _ := NewEngine(Config{ScriptsDir: d, EntryFile: entry}, newMockHost())
		if err := e.Load(); err == nil {
			t.Fatalf("expected error for EntryFile %q", entry)
		}
		e.Close()
	}

	// Main functional edge cases
	dir := t.TempDir()
	host := newMockHost()
	host.freeTileOK = false
	host.addPlayer(PlayerSnapshot{CharID: 20, Name: "Edge", IsGM: true})

	writeTestFile(t, filepath.Join(dir, "init.lua"), `
		local npc = sa.world.spawn_npc({ name = "NpcA", sprite = 16017, floor = 1000, x = 75, y = 92 })
		assert(string.find(tostring(npc), "Npc(", 1, true) ~= nil)

		-- Short-form sa.on_command + overwrite
		sa.on_command("dup", function(p, args) p:sys_msg("v1") end)
		sa.on_command("dup", { desc = "v2", gm_only = false }, function(p, args)
			assert(string.find(tostring(p), "Player(", 1, true) ~= nil)
			p:sys_msg("v2:" .. args)
		end)

		npc:on_talk(function(p)
			p:select("Choose", {"X"}, function(idx, label)
				if not idx then sa.kv.set("cancel_sel", "1") end
			end)
		end)

		sa.on_command("edge", { gm_only = false }, function(p, args)
			assert(sa.world.find_player("nobody") == nil)
			assert(sa.world.find_free_tile(1000, 75, 92) == nil)
			sa.world.announce("custom_color", 2)

			-- Input short form (no opts table)
			p:input("Prompt", function(txt)
				if txt == nil then
					sa.kv.set("cancel_inp", "1")
					p:alert("NoCb")
				end
			end)

			-- Argument & handle validation via pcall
			assert(not pcall(sa.on, "unknown_event", function() end))
			assert(not pcall(sa.on, "login", 123))
			assert(not pcall(sa.on_item, "bad", function() end))
			assert(not pcall(sa.on_item, 1, "bad"))
			assert(not pcall(sa.on_command, "", function() end))
			assert(not pcall(sa.on_command, "x", "bad", function() end))
			assert(not pcall(sa.on_unload, 123))
			assert(not pcall(sa.after, 10, 123))
			assert(not pcall(sa.every, 0, function() end))
			assert(not pcall(sa.every, 10, "notfn"))
			assert(not pcall(sa.world.spawn_npc, {}))
			assert(not pcall(sa.world.spawn_npc, { name = "X" }))
			assert(not pcall(p.is_online, "not_a_player"))
			assert(not pcall(npc.id, "not_an_npc"))
			assert(not pcall(p.start_battle, p, {}))
			assert(not pcall(p.start_battle, p, { enemies = { "bad" } }))

			-- Host StartBattle failure & stale npc in StartBattle
			local ok_b, err_b = p:start_battle({ enemies = { { id = 9 } } }, function() end)
			assert(ok_b == false and type(err_b) == "string")

			local tmp_npc = sa.world.spawn_npc({ name = "Tmp", sprite = 16017, floor = 1000, x = 76, y = 92 })
			tmp_npc:despawn()
			local ok_s, err_s = p:start_battle({ enemies = { { id = 9 } }, npc = tmp_npc }, function() end)
			assert(ok_s == false and err_s == "stale npc handle")
		end)

		sa.on_item(8888, function(p, slot, target)
			return false
		end)
		sa.on_item(8889, function(p, slot, target)
			error("item boom")
		end)

		sa.on_command("despawn_npc", { gm_only = false }, function(p, args)
			npc:despawn()
		end)

		sa.on_command("open_select", { gm_only = false }, function(p, args)
			p:select("Choose", {"X"}, function(idx, label)
				if not idx then sa.kv.set("cancel_sel2", "1") end
			end)
		end)

		sa.on_command("open_confirm", { gm_only = false }, function(p, args)
			p:confirm("Yes?", function(yes)
				sa.kv.set("conf_cancel", tostring(yes))
			end)
		end)
	`)

	eng := newTestEngine(t, dir, host)
	if err := eng.Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}

	// Unknown command returns handled=false
	if handled, _ := eng.OnCommand(20, true, "nonexistent", ""); handled {
		t.Fatal("expected unknown command not handled")
	}

	// Overwritten command runs v2
	if handled, errMsg := eng.OnCommand(20, false, "dup", "hi"); !handled || errMsg != "" {
		t.Fatalf("dup command failed: %v %q", handled, errMsg)
	}
	if got := host.sysMsgs[20][len(host.sysMsgs[20])-1]; got != "4:v2:hi" {
		t.Fatalf("unexpected dup output: %q", got)
	}

	// Trigger edge command with StartBattle error
	host.battleErr = errors.New("battle blocked")
	if handled, errMsg := eng.OnCommand(20, false, "edge", ""); !handled || errMsg != "" {
		t.Fatalf("edge command failed: %v %q", handled, errMsg)
	}

	// Cancel input window
	var inputTok uint64
	for _, w := range host.windows {
		if w.Kind == WindowInput {
			inputTok = w.Token
		}
	}
	eng.OnWindowReply(20, inputTok, WindowReply{Canceled: true})
	if host.GetKV("cancel_inp") != "1" {
		t.Fatal("expected cancel_inp=1")
	}

	// Reply to NoCb alert opened inside input callback
	alertTok := host.windows[len(host.windows)-1].Token
	eng.OnWindowReply(20, alertTok, WindowReply{})

	// Cancel select window
	_, _ = eng.OnCommand(20, false, "open_select", "")
	sel2Tok := host.windows[len(host.windows)-1].Token
	eng.OnWindowReply(20, sel2Tok, WindowReply{Canceled: true})
	if host.GetKV("cancel_sel2") != "1" {
		t.Fatal("expected cancel_sel2=1")
	}

	// Item hook returning false / throwing error
	if eng.OnItemUse(20, 6, 8888, 0) {
		t.Fatal("expected item 8888 to return false")
	}
	if eng.OnItemUse(20, 6, 8889, 0) {
		t.Fatal("expected item 8889 error to return false")
	}

	// Cancel confirm window
	_, _ = eng.OnCommand(20, false, "open_confirm", "")
	confTok := host.windows[len(host.windows)-1].Token
	eng.OnWindowReply(20, confTok, WindowReply{Canceled: true})
	if host.GetKV("conf_cancel") != "false" {
		t.Fatal("expected conf_cancel=false")
	}

	// NPC talk -> despawn NPC -> window reply must be cleared and ignored
	var talkNpcID int
	for id := range host.npcs {
		talkNpcID = id
	}
	eng.OnNpcTalk(20, talkNpcID)
	selTok := host.windows[len(host.windows)-1].Token
	_, _ = eng.OnCommand(20, false, "despawn_npc", "")
	eng.OnWindowReply(20, selTok, WindowReply{Canceled: true})
	if host.GetKV("cancel_sel") != "" {
		t.Fatal("expected NPC window cleared on despawn")
	}
	// Talking to already-despawned NPC is a safe no-op
	eng.OnNpcTalk(20, talkNpcID)

	// SendWindow error rolls back token cleanly
	host.sendWinErr = errors.New("busy")
	_, _ = eng.OnCommand(20, false, "open_confirm", "")
	host.sendWinErr = nil

	// After Close(), all hooks safely no-op
	eng.Close()
	eng.Tick(time.Now())
	eng.OnLogin(20)
	eng.OnLogout(20)
	eng.OnNpcTalk(20, talkNpcID)
	eng.OnBattleEnd(20, "win", 0)
	eng.OnLevelUp(20, 1, 2)
	eng.OnWindowReply(20, 1, WindowReply{})
	if eng.HasItemHook(1234) || eng.OnItemUse(20, 6, 1234, 0) {
		t.Fatal("closed engine should not handle items")
	}
	if h, _ := eng.OnCommand(20, true, "dup", ""); h || eng.Commands(true) != nil {
		t.Fatal("closed engine should not handle commands")
	}
}

func TestPlayerHandleDuringLoadReloadAndStaleGeneration(t *testing.T) {
	dir := t.TempDir()
	host := newMockHost()
	host.addPlayer(PlayerSnapshot{CharID: 1, Name: "InitHero"})

	writeTestFile(t, filepath.Join(dir, "init.lua"), `
		local p = sa.world.find_player(1)
		assert(p and p:is_online())
		assert(p:alert("hello_on_load", function()
			sa.kv.set("load_win", "ok")
		end))
		assert(p:start_battle({ enemies = { { id = 9 } } }, function(res, survivors)
			sa.kv.set("load_battle", res .. ":" .. #survivors)
		end))
	`)

	eng := newTestEngine(t, dir, host)
	if err := eng.Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(host.windows) != 1 || host.windows[0].Title != "hello_on_load" {
		t.Fatalf("expected load window, got %+v", host.windows)
	}
	eng.OnWindowReply(1, host.windows[0].Token, WindowReply{})
	if host.GetKV("load_win") != "ok" {
		t.Fatalf("expected load_win=ok, got %q", host.GetKV("load_win"))
	}
	if host.lastBattleEnd == nil {
		t.Fatal("expected battle callback from Load()")
	}
	host.lastBattleEnd("win", []int{1})
	if host.GetKV("load_battle") != "win:1" {
		t.Fatalf("expected load_battle=win:1, got %q", host.GetKV("load_battle"))
	}

	impl := eng.(*engine)
	oldVM := impl.vm
	staleHandle := &playerHandle{eng: impl, vm: oldVM, reg: oldVM.reg, charID: 1}
	if !staleHandle.isActive() || !staleHandle.isOnline() {
		t.Fatal("expected current-generation playerHandle active and online")
	}

	// Reload with top-level confirm + start_battle
	writeTestFile(t, filepath.Join(dir, "init.lua"), `
		local p = sa.world.find_player(1)
		assert(p and p:is_online())
		assert(p:confirm("hello_on_reload", function(yes)
			sa.kv.set("reload_win", tostring(yes))
		end))
		assert(p:start_battle({ enemies = { { id = 12 } } }, function(res, survivors)
			sa.kv.set("reload_battle", res .. ":" .. #survivors)
		end))
	`)
	if _, err := eng.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if staleHandle.isActive() || staleHandle.isOnline() {
		t.Fatal("expected old-generation playerHandle to be inactive after Reload")
	}
	if staleHandle.openWindow(WindowSpec{Kind: WindowAlert, Title: "stale"}, nil, rt.NilValue) {
		t.Fatal("expected stale playerHandle.openWindow to fail")
	}

	if len(host.windows) != 2 || host.windows[1].Title != "hello_on_reload" {
		t.Fatalf("expected reload window, got %+v", host.windows)
	}
	if host.windows[1].Token <= host.windows[0].Token {
		t.Fatalf("expected monotonic window token across Reload, got %d <= %d", host.windows[1].Token, host.windows[0].Token)
	}
	eng.OnWindowReply(1, host.windows[1].Token, WindowReply{Canceled: false})
	if host.GetKV("reload_win") != "true" {
		t.Fatalf("expected reload_win=true, got %q", host.GetKV("reload_win"))
	}
	host.lastBattleEnd("lose", nil)
	if host.GetKV("reload_battle") != "lose:0" {
		t.Fatalf("expected reload_battle=lose:0, got %q", host.GetKV("reload_battle"))
	}

	// Failed Reload rollback must invalidate candidate battle callback
	writeTestFile(t, filepath.Join(dir, "init.lua"), `
		local p = sa.world.find_player(1)
		assert(p:start_battle({ enemies = { { id = 15 } } }, function(res, survivors)
			sa.kv.set("rolled_back_battle", "should_not_run")
		end))
		error("fail after start_battle")
	`)
	if _, err := eng.Reload(); err == nil {
		t.Fatal("expected failed Reload")
	}
	host.lastBattleEnd("win", []int{1})
	if host.GetKV("rolled_back_battle") != "" {
		t.Fatal("rolled-back candidate battle callback must not fire")
	}
}

func TestCloseRunsUnloadBeforeClosingHandles(t *testing.T) {
	dir := t.TempDir()
	host := newMockHost()
	host.addPlayer(PlayerSnapshot{CharID: 1, Name: "Hero"})

	writeTestFile(t, filepath.Join(dir, "init.lua"), `
		local npc = sa.world.spawn_npc({ name = "Closer", sprite = 16017, floor = 1000, x = 75, y = 92 })
		local p = sa.world.find_player(1)
		assert(npc:is_valid() and p:is_online())
		sa.on_unload(function()
			assert(npc:is_valid() == true, "expected npc:is_valid() == true during Close on_unload")
			assert(p:is_online() == true, "expected p:is_online() == true during Close on_unload")
			sa.kv.set("close_unload_count", tostring((tonumber(sa.kv.get("close_unload_count")) or 0) + 1))
		end)
	`)

	eng := newTestEngine(t, dir, host)
	if err := eng.Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	eng.Close()
	if host.GetKV("close_unload_count") != "1" {
		t.Fatalf("expected close_unload_count=1, got %q", host.GetKV("close_unload_count"))
	}
	if len(host.npcs) != 0 {
		t.Fatalf("expected NPCs despawned on Close, got %d", len(host.npcs))
	}
	// Double Close() must be a no-op
	eng.Close()
	if host.GetKV("close_unload_count") != "1" {
		t.Fatalf("expected double Close to be no-op, got count=%q", host.GetKV("close_unload_count"))
	}
}

func TestNpcTalkWindowNpcIDScopedToTalker(t *testing.T) {
	dir := t.TempDir()
	host := newMockHost()
	host.addPlayer(PlayerSnapshot{CharID: 1, Name: "Talker"})
	host.addPlayer(PlayerSnapshot{CharID: 2, Name: "Other"})

	writeTestFile(t, filepath.Join(dir, "init.lua"), `
		local npc = sa.world.spawn_npc({ name = "TalkNpc", sprite = 16017, floor = 1000, x = 75, y = 92 })
		npc:on_talk(function(p)
			local other = sa.world.find_player(2)
			assert(other)
			assert(other:alert("for_other"))
			assert(p:alert("for_talker", function()
				local o2 = sa.world.find_player(2)
				assert(o2:alert("for_other_in_reply"))
				assert(p:alert("for_talker_in_reply"))
			end))
		end)
	`)

	eng := newTestEngine(t, dir, host)
	if err := eng.Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	var npcID int
	for id := range host.npcs {
		npcID = id
	}

	eng.OnNpcTalk(1, npcID)
	if len(host.windows) != 2 {
		t.Fatalf("expected 2 windows, got %d", len(host.windows))
	}
	if host.windows[0].Title != "for_other" || host.windows[0].NpcID != 0 {
		t.Fatalf("expected other player window NpcID=0, got %+v", host.windows[0])
	}
	if host.windows[1].Title != "for_talker" || host.windows[1].NpcID != npcID {
		t.Fatalf("expected talker window NpcID=%d, got %+v", npcID, host.windows[1])
	}

	// Same scoping inside OnWindowReply
	eng.OnWindowReply(1, host.windows[1].Token, WindowReply{})
	if len(host.windows) != 4 {
		t.Fatalf("expected 4 windows total, got %d", len(host.windows))
	}
	if host.windows[2].Title != "for_other_in_reply" || host.windows[2].NpcID != 0 {
		t.Fatalf("expected other player reply window NpcID=0, got %+v", host.windows[2])
	}
	if host.windows[3].Title != "for_talker_in_reply" || host.windows[3].NpcID != npcID {
		t.Fatalf("expected talker reply window NpcID=%d, got %+v", npcID, host.windows[3])
	}
}

func TestTimerMsClamping(t *testing.T) {
	dir := t.TempDir()
	host := newMockHost()
	writeTestFile(t, filepath.Join(dir, "init.lua"), `
		local big = math.maxinteger
		local id1 = sa.after(big, function()
			sa.kv.set("clamped_after", "fired")
		end)
		local id2 = sa.every(big, function()
			sa.kv.set("clamped_every", "fired")
		end)
		assert(id1 > 0 and id2 > 0)
	`)

	eng := newTestEngine(t, dir, host)
	if err := eng.Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	// Must NOT overflow negative and fire immediately on Tick(now)
	eng.Tick(time.Now().Add(time.Hour))
	if host.GetKV("clamped_after") != "" || host.GetKV("clamped_every") != "" {
		t.Fatal("clamped large timer overflowed and fired prematurely")
	}
}

func TestEntryFileErrorSanitization(t *testing.T) {
	assertSanitized := func(t *testing.T, err error, sensitive ...string) {
		t.Helper()
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		msg := err.Error()
		if !strings.Contains(msg, "init.lua") {
			t.Fatalf("expected error to mention init.lua, got %q", msg)
		}
		for _, s := range sensitive {
			if s != "" && strings.Contains(msg, s) {
				t.Fatalf("error leaked host path %q: %q", s, msg)
			}
		}
	}

	t.Run("missing_init_on_load_and_reload", func(t *testing.T) {
		dir := t.TempDir()
		realDir, _ := filepath.EvalSymlinks(dir)
		eng := newTestEngine(t, dir, newMockHost())

		assertSanitized(t, eng.Load(), dir, realDir)

		writeTestFile(t, filepath.Join(dir, "init.lua"), `sa.kv.set("ok", "1")`)
		if err := eng.Load(); err != nil {
			t.Fatalf("initial Load failed: %v", err)
		}
		if err := os.Remove(filepath.Join(dir, "init.lua")); err != nil {
			t.Fatalf("remove init.lua: %v", err)
		}
		_, reloadErr := eng.Reload()
		assertSanitized(t, reloadErr, dir, realDir)
	})

	t.Run("broken_symlink_init_on_reload", func(t *testing.T) {
		dir := t.TempDir()
		realDir, _ := filepath.EvalSymlinks(dir)
		target := filepath.Join(dir, "missing_target.lua")
		writeTestFile(t, filepath.Join(dir, "init.lua"), `sa.kv.set("ok", "1")`)
		eng := newTestEngine(t, dir, newMockHost())
		if err := eng.Load(); err != nil {
			t.Fatalf("initial Load failed: %v", err)
		}
		if err := os.Remove(filepath.Join(dir, "init.lua")); err != nil {
			t.Fatalf("remove init.lua: %v", err)
		}
		if err := os.Symlink(target, filepath.Join(dir, "init.lua")); err != nil {
			t.Skipf("symlink skipped: %v", err)
		}
		_, reloadErr := eng.Reload()
		assertSanitized(t, reloadErr, dir, realDir, target)
	})

	t.Run("symlink_to_meta_lua_rejected", func(t *testing.T) {
		dir := t.TempDir()
		realDir, _ := filepath.EvalSymlinks(dir)
		metaTarget := filepath.Join(dir, "api.meta.lua")
		writeTestFile(t, metaTarget, `---@meta`)
		if err := os.Symlink(metaTarget, filepath.Join(dir, "init.lua")); err != nil {
			t.Skipf("symlink skipped: %v", err)
		}
		eng := newTestEngine(t, dir, newMockHost())
		assertSanitized(t, eng.Load(), dir, realDir, metaTarget)
	})
}

func TestNpcStepTurnRoamBindings(t *testing.T) {
	dir := t.TempDir()
	host := newMockHost()
	writeTestFile(t, filepath.Join(dir, "init.lua"), `
		local npc = sa.world.spawn_npc({ name = "Roamer", sprite = 100250, floor = 1000, x = 80, y = 90, dir = 0 })
		assert(npc:turn(6) == true)
		local _, _, _, d = npc:pos()
		assert(d == 6)

		assert(npc:step(5) == true) -- dir 5 = (+1, 0)
		local _, x, y, d2 = npc:pos()
		assert(x == 81 and y == 90 and d2 == 5)

		assert(npc:roam() == true)
		assert(npc:roam(4, 80, 90) == true)
		assert(not pcall(function() npc:roam(4, 80) end))
		assert(npc:step(99) == false)

		npc:despawn()
		local ok1, err1 = npc:step(1)
		assert(ok1 == nil and err1 == "stale npc handle")
		local ok2, err2 = npc:turn(1)
		assert(ok2 == nil and err2 == "stale npc handle")
		local ok3, err3 = npc:roam(4)
		assert(ok3 == nil and err3 == "stale npc handle")
	`)
	eng := newTestEngine(t, dir, host)
	if err := eng.Load(); err != nil {
		t.Fatalf("Load failed: %v", err)
	}
}

func TestOnCommandReservedAndNormalization(t *testing.T) {
	dir := t.TempDir()
	host := newMockHost()
	writeTestFile(t, filepath.Join(dir, "init.lua"), `
		-- Leading slash is normalized cleanly
		sa.on_command("/quiz", { gm_only = false }, function(p, args) end)

		-- Reserved always-blocked names
		assert(not pcall(function() sa.on_command("lua", function() end) end))
		assert(not pcall(function() sa.on_command("reloadlua", function() end) end))
		assert(not pcall(function() sa.on_command("bad space", function() end) end))
		assert(not pcall(function() sa.on_command("a/b", function() end) end))

		-- Public commands cannot shadow native /tell or built-in GM commands
		assert(not pcall(function() sa.on_command("tell", { gm_only = false }, function() end) end))
		assert(not pcall(function() sa.on_command("warp", { gm_only = false }, function() end) end))
		assert(not pcall(function() sa.on_command("LV", { gm_only = false }, function() end) end))
	`)
	eng := newTestEngine(t, dir, host)
	if err := eng.Load(); err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	cmds := eng.Commands(false)
	if len(cmds) != 1 || cmds[0].Name != "quiz" {
		t.Fatalf("expected normalized public command 'quiz', got %+v", cmds)
	}
}
