package script

import (
	"errors"
	"log/slog"
	"time"
)

var (
	ErrDisabled    = errors.New("script: disabled")
	ErrStaleHandle = errors.New("script: stale handle")
	ErrNotFound    = errors.New("script: not found")
	ErrQuota       = errors.New("script: execution quota exceeded")
)

const (
	DefaultCPULimit     uint64 = 2_000_000 // per-callback CPU budget
	DefaultInitCPULimit uint64 = 10_000_000
	DefaultMemLimitMB   int    = 8 // per-callback memory budget in MiB (init uses 5x)
	DefaultInitMemMB    int    = 40
)

type Config struct {
	ScriptsDir string // Root directory for init.lua and require(); empty disables scripting.
	EntryFile  string // Defaults to "init.lua".
	CPULimit   uint64 // <= 0 uses DefaultCPULimit
	MemLimitMB int    // <= 0 uses DefaultMemLimitMB
	Log        *slog.Logger
}

type WindowKind string

const (
	WindowAlert   WindowKind = "alert"   // message + BtnOK
	WindowConfirm WindowKind = "confirm" // message + BtnYesNo
	WindowSelect  WindowKind = "select"  // select + selStartLine + BtnCancel
	WindowInput   WindowKind = "input"   // input (or wideinput when Wide=true) + BtnOK|BtnCancel
)

type WindowSpec struct {
	Kind    WindowKind
	Title   string   // Header text (for select, formatted above options; for alert/confirm/input, body text)
	Options []string // Only for WindowSelect
	Wide    bool     // Only for WindowInput (selects "wideinput" vs "input")
	NpcID   int      // 0 if opened from command/event, >= 3_000_000 if opened from dynamic NPC
	Token   uint64   // Opaque script callback token stored on world.npcWindow
}

type WindowReply struct {
	Button   int    // world.Btn* bitmask (0 on select row click)
	Data     string // input text or 1-based option index string
	Canceled bool   // true if BtnCancel/BtnNo/empty select
	Choice   int    // 1-based choice for WindowSelect (0 if canceled/invalid)
}

type NpcSpec struct {
	Name   string
	Sprite int
	Floor  int
	X      int
	Y      int
	Dir    int // 0..7
}

type EnemySpec struct {
	ID    int // enemy1.txt ID
	Level int // <= 0 uses enemy LvMin
}

type BattleSpec struct {
	NpcID   int // 0 if not tied to a dynamic NPC; >0 attaches NPC for busy/music checks
	Enemies []EnemySpec
}

type CommandInfo struct {
	Name   string
	Desc   string
	GMOnly bool
}

type PlayerSnapshot struct {
	CharID   int
	Name     string
	Account  string
	IsGM     bool
	Level    int
	Trans    int
	Gold     int
	Fame     int // displayed fame (internal Fame / 100) or raw? See contract note below!
	Floor    int
	X        int
	Y        int
	Dir      int
	InBattle bool
}

type NpcPos struct {
	Floor int
	X     int
	Y     int
	Dir   int
}

// Host is implemented by *world.World (via script_bridge.go). All methods are invoked synchronously on the World goroutine.
type Host interface {
	// World info & broadcast
	LineName() string
	Announce(text string, color int)
	OnlinePlayerIDs() []int
	FindPlayer(nameOrID string) (int, bool)
	FindFreeTile(floor, x, y, radius int) (fx, fy int, ok bool)

	// Player queries & mutations
	PlayerExists(charID int) bool
	PlayerSnapshot(charID int) (PlayerSnapshot, bool)
	SysMsg(charID int, text string, color int)
	Warp(charID, floor, x, y, dir int) bool
	Heal(charID int) bool
	AddGold(charID, delta int) bool
	AddExp(charID, amount int) (levelsGained int)
	AddFame(charID, delta int) bool // delta in displayed fame points (scaled x100 internally like /fame & /fm)
	GiveItem(charID, itemID, count int) (given int)
	HasItem(charID, itemID, count int) bool
	TakeItem(charID, itemID, count int) bool
	ConsumeSlot(charID, slot, count int) bool
	GivePet(charID, enemyID, level int) bool
	GetCharData(charID int, key string) string
	SetCharData(charID int, key, val string)

	// Windows & battles
	SendWindow(charID int, spec WindowSpec) error
	StartBattle(charID int, spec BattleSpec, onEnd func(result string, survivorIDs []int)) error

	// Dynamic NPC primitives (IDs >= 3_000_000)
	SpawnNPC(spec NpcSpec) (npcID int, err error)
	DespawnNPC(npcID int)
	MoveNPC(npcID, floor, x, y, dir int) bool
	StepNPC(npcID, dir int) bool
	TurnNPC(npcID, dir int) bool
	RoamNPC(npcID, anchorX, anchorY, radius int) bool
	NpcSay(npcID int, text string)
	NpcPos(npcID int) (NpcPos, bool)
	NpcInBattle(npcID int) bool

	// World KV persistence (non-blocking memory cache + async store.PutKV)
	GetKV(key string) string
	SetKV(key, val string)
}

type ReloadStats struct {
	Duration   time.Duration
	Modules    int
	DynamicNPC int
	Timers     int
}

type Engine interface {
	Load() error
	Reload() (ReloadStats, error)
	Close()
	ActiveCounts() (npcs, timers int)

	// World -> Script hooks (called on World goroutine)
	Tick(now time.Time)
	OnLogin(charID int)
	OnLogout(charID int)
	OnNpcTalk(charID, npcID int)
	HasItemHook(itemID int) bool
	OnItemUse(charID, slot, itemID, target int) bool
	OnBattleEnd(charID int, result string, npcID int)
	OnLevelUp(charID, oldLevel, newLevel int)
	OnWindowReply(charID int, token uint64, reply WindowReply)
	OnCommand(charID int, isGM bool, subcmd, args string) (handled bool, errMsg string)
	Commands(isGM bool) []CommandInfo
}
