package script

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	rt "github.com/arnodel/golua/runtime"
)

type engine struct {
	cfg                Config
	host               Host
	vm                 *vmState
	genSeq             uint64
	nextWindowToken    uint64
	closed             bool
	closing            bool
	tickNow            time.Time
	activeDialogNpcID  int
	activeDialogCharID int
}

// NewEngine creates a GoLua scripting engine bound to cfg and host.
// Returns (nil, ErrDisabled) when cfg.ScriptsDir is empty.
func NewEngine(cfg Config, host Host) (Engine, error) {
	if cfg.ScriptsDir == "" {
		return nil, ErrDisabled
	}
	if host == nil {
		return nil, errors.New("script: host must not be nil")
	}
	if cfg.EntryFile == "" {
		cfg.EntryFile = "init.lua"
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	return &engine{
		cfg:  cfg,
		host: host,
	}, nil
}

func (e *engine) logger() *slog.Logger {
	if e.cfg.Log != nil {
		return e.cfg.Log
	}
	return slog.Default()
}

func (e *engine) allocWindowToken() uint64 {
	e.nextWindowToken++
	return e.nextWindowToken
}

func (e *engine) currentNow() time.Time {
	if !e.tickNow.IsZero() {
		return e.tickNow
	}
	return time.Now()
}

func (e *engine) Load() error {
	if e.closed || e.closing {
		return ErrDisabled
	}
	e.genSeq++
	cand, err := e.buildCandidate(e.genSeq)
	if err != nil {
		return err
	}
	if e.vm != nil {
		e.teardownVM(e.vm)
	}
	cand.reg.loading = false
	cand.reg.active = true
	e.vm = cand
	return nil
}

func (e *engine) Reload() (ReloadStats, error) {
	if e.closed || e.closing {
		return ReloadStats{}, ErrDisabled
	}
	start := time.Now()
	e.genSeq++
	cand, err := e.buildCandidate(e.genSeq)
	if err != nil {
		return ReloadStats{}, err
	}

	if old := e.vm; old != nil {
		e.teardownVM(old)
	}
	cand.reg.loading = false
	cand.reg.active = true
	e.vm = cand

	return ReloadStats{
		Duration:   time.Since(start),
		Modules:    cand.moduleCount,
		DynamicNPC: cand.reg.activeNpcCount(),
		Timers:     cand.reg.activeTimerCount(),
	}, nil
}

func (e *engine) buildCandidate(gen uint64) (*vmState, error) {
	cand, err := newSandboxedVM(e, gen)
	if err != nil {
		return nil, err
	}
	cand.reg.loading = true

	entryPath, relSlash, err := cand.resolveEntryFile(e.cfg.EntryFile)
	if err != nil {
		cand.reg.clearAll()
		cand.rt.Close(nil)
		return nil, err
	}

	src, err := os.ReadFile(entryPath)
	if err != nil {
		cand.reg.clearAll()
		cand.rt.Close(nil)
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("script: read %s: not found", relSlash)
		}
		return nil, fmt.Errorf("script: read %s: failed", relSlash)
	}

	initCPU, initMem := e.initLimits()
	loadErr := e.runWithQuota(cand, initCPU, initMem, "load:"+relSlash, func(t *rt.Thread) error {
		clos, err := cand.rt.CompileAndLoadLuaChunk("@"+relSlash, src, rt.TableValue(cand.rt.GlobalEnv()))
		if err != nil {
			return err
		}
		_, err = rt.Call1(t, rt.FunctionValue(clos))
		return err
	})
	if loadErr != nil {
		e.rollbackCandidate(cand)
		return nil, loadErr
	}
	return cand, nil
}

func (e *engine) rollbackCandidate(cand *vmState) {
	if cand == nil {
		return
	}
	for i := len(cand.reg.npcOrder) - 1; i >= 0; i-- {
		npcID := cand.reg.npcOrder[i]
		if ent := cand.reg.npcs[npcID]; ent != nil && !ent.despawned {
			ent.despawned = true
			e.host.DespawnNPC(npcID)
		}
	}
	cand.reg.clearAll()
	cand.rt.Close(nil)
}

func (e *engine) teardownVM(vm *vmState) {
	if vm == nil {
		return
	}
	// Run on_unload hooks best-effort within callback quota.
	if len(vm.reg.unloadHooks) > 0 {
		cpu, mem := e.callbackLimits()
		for _, fn := range vm.reg.unloadHooks {
			_ = e.runWithQuota(vm, cpu, mem, "on_unload", func(t *rt.Thread) error {
				return callVoid(t, fn)
			})
		}
	}
	for i := len(vm.reg.npcOrder) - 1; i >= 0; i-- {
		npcID := vm.reg.npcOrder[i]
		if ent := vm.reg.npcs[npcID]; ent != nil && !ent.despawned {
			ent.despawned = true
			e.host.DespawnNPC(npcID)
		}
	}
	vm.reg.clearAll()
	vm.rt.Close(nil)
}

func (e *engine) Close() {
	if e.closed || e.closing {
		return
	}
	e.closing = true
	if e.vm != nil {
		e.teardownVM(e.vm)
		e.vm = nil
	}
	e.closed = true
	e.closing = false
}

func (e *engine) ActiveCounts() (npcs, timers int) {
	if e.closed || e.closing || e.vm == nil || e.vm.reg == nil {
		return 0, 0
	}
	return e.vm.reg.activeNpcCount(), e.vm.reg.activeTimerCount()
}

func (e *engine) Tick(now time.Time) {
	if e.closed || e.closing || e.vm == nil || e.vm.reg == nil || e.vm.reg.disposed {
		return
	}
	prevNow := e.tickNow
	e.tickNow = now
	defer func() { e.tickNow = prevNow }()

	vm := e.vm
	due := vm.reg.dueTimers(now)
	if len(due) == 0 {
		return
	}
	cpu, mem := e.callbackLimits()
	for _, tm := range due {
		if e.closed || e.closing || e.vm != vm || vm.reg.disposed {
			return
		}
		//Note: one-shot timers already removed by dueTimers; repeating timers might have been canceled by an earlier callback in the same tick.
		if tm.repeat && tm.canceled {
			continue
		}
		_ = e.runWithQuota(vm, cpu, mem, fmt.Sprintf("timer:%d", tm.id), func(t *rt.Thread) error {
			return callVoid(t, tm.fn)
		})
	}
}

func (e *engine) OnLogin(charID int) {
	e.callEvent("login", charID, func(vm *vmState) []rt.Value {
		return []rt.Value{newPlayerValue(vm, e, charID)}
	})
}

func (e *engine) OnLogout(charID int) {
	if e.closed || e.closing || e.vm == nil || e.vm.reg == nil || e.vm.reg.disposed {
		return
	}
	e.vm.reg.clearCharWindows(charID)
	e.callEvent("logout", charID, func(vm *vmState) []rt.Value {
		return []rt.Value{newPlayerValue(vm, e, charID)}
	})
}

func (e *engine) OnNpcTalk(charID, npcID int) {
	if e.closed || e.closing || e.vm == nil || e.vm.reg == nil || e.vm.reg.disposed {
		return
	}
	vm := e.vm
	ent, ok := vm.reg.npcs[npcID]
	if !ok || ent.despawned || ent.onTalk.IsNil() {
		return
	}

	prevNpc := e.activeDialogNpcID
	prevChar := e.activeDialogCharID
	e.activeDialogNpcID = npcID
	e.activeDialogCharID = charID
	defer func() {
		e.activeDialogNpcID = prevNpc
		e.activeDialogCharID = prevChar
	}()

	cpu, mem := e.callbackLimits()
	_ = e.runWithQuota(vm, cpu, mem, fmt.Sprintf("npc_talk:%d", npcID), func(t *rt.Thread) error {
		return callVoid(t, ent.onTalk, newPlayerValue(vm, e, charID))
	})
}

func (e *engine) HasItemHook(itemID int) bool {
	if e.closed || e.closing || e.vm == nil || e.vm.reg == nil || e.vm.reg.disposed {
		return false
	}
	fn, ok := e.vm.reg.itemHooks[itemID]
	return ok && !fn.IsNil()
}

func (e *engine) OnItemUse(charID, slot, itemID, target int) bool {
	if e.closed || e.closing || e.vm == nil || e.vm.reg == nil || e.vm.reg.disposed {
		return false
	}
	vm := e.vm
	fn, ok := vm.reg.itemHooks[itemID]
	if !ok || fn.IsNil() {
		return false
	}
	cpu, mem := e.callbackLimits()
	var handled bool
	err := e.runWithQuota(vm, cpu, mem, fmt.Sprintf("item_use:%d", itemID), func(t *rt.Thread) error {
		res, err := rt.Call1(t, fn,
			newPlayerValue(vm, e, charID),
			rt.IntValue(int64(slot)),
			rt.IntValue(int64(target)),
		)
		if err != nil {
			return err
		}
		handled = rt.Truth(res)
		return nil
	})
	if err != nil {
		return false
	}
	return handled
}

func (e *engine) OnBattleEnd(charID int, result string, npcID int) {
	e.callEvent("battle_end", charID, func(vm *vmState) []rt.Value {
		npcVal := rt.NilValue
		if npcID > 0 {
			npcVal = rt.IntValue(int64(npcID))
		}
		return []rt.Value{
			newPlayerValue(vm, e, charID),
			rt.StringValue(result),
			npcVal,
		}
	})
}

func (e *engine) OnLevelUp(charID, oldLevel, newLevel int) {
	e.callEvent("level_up", charID, func(vm *vmState) []rt.Value {
		return []rt.Value{
			newPlayerValue(vm, e, charID),
			rt.IntValue(int64(newLevel)),
			rt.IntValue(int64(oldLevel)),
		}
	})
}

func (e *engine) OnWindowReply(charID int, token uint64, reply WindowReply) {
	if e.closed || e.closing || e.vm == nil || e.vm.reg == nil || e.vm.reg.disposed {
		return
	}
	vm := e.vm
	cb, ok := vm.reg.popWindow(charID, token)
	if !ok || cb.fn.IsNil() {
		return
	}

	prevNpc := e.activeDialogNpcID
	prevChar := e.activeDialogCharID
	e.activeDialogNpcID = cb.npcID
	e.activeDialogCharID = charID
	defer func() {
		e.activeDialogNpcID = prevNpc
		e.activeDialogCharID = prevChar
	}()

	cpu, mem := e.callbackLimits()
	_ = e.runWithQuota(vm, cpu, mem, fmt.Sprintf("window_reply:%s", cb.kind), func(t *rt.Thread) error {
		switch cb.kind {
		case WindowAlert:
			return callVoid(t, cb.fn)
		case WindowConfirm:
			return callVoid(t, cb.fn, rt.BoolValue(!reply.Canceled))
		case WindowSelect:
			if reply.Canceled || reply.Choice < 1 || reply.Choice > len(cb.options) {
				return callVoid(t, cb.fn, rt.NilValue, rt.NilValue)
			}
			label := cb.options[reply.Choice-1]
			return callVoid(t, cb.fn, rt.IntValue(int64(reply.Choice)), rt.StringValue(label))
		case WindowInput:
			if reply.Canceled {
				return callVoid(t, cb.fn, rt.NilValue)
			}
			return callVoid(t, cb.fn, rt.StringValue(reply.Data))
		default:
			return nil
		}
	})
}

func (e *engine) OnCommand(charID int, isGM bool, subcmd, args string) (handled bool, errMsg string) {
	if e.closed || e.closing || e.vm == nil || e.vm.reg == nil || e.vm.reg.disposed {
		return false, ""
	}
	vm := e.vm
	cmd, ok := vm.reg.commands[subcmd]
	if !ok || cmd == nil {
		return false, ""
	}
	if cmd.info.GMOnly && !isGM {
		return true, "权限不足：该命令仅限 GM 使用"
	}
	cpu, mem := e.callbackLimits()
	err := e.runWithQuota(vm, cpu, mem, "command:"+subcmd, func(t *rt.Thread) error {
		return callVoid(t, cmd.fn, newPlayerValue(vm, e, charID), rt.StringValue(args))
	})
	if err != nil {
		return true, err.Error()
	}
	return true, ""
}

func (e *engine) Commands(isGM bool) []CommandInfo {
	if e.closed || e.closing || e.vm == nil || e.vm.reg == nil || e.vm.reg.disposed {
		return nil
	}
	return e.vm.reg.commandsList(isGM)
}

func (e *engine) callEvent(ev string, charID int, buildArgs func(vm *vmState) []rt.Value) {
	if e.closed || e.closing || e.vm == nil || e.vm.reg == nil || e.vm.reg.disposed {
		return
	}
	vm := e.vm
	hooks := vm.reg.eventHooks[ev]
	if len(hooks) == 0 {
		return
	}
	cpu, mem := e.callbackLimits()
	for _, fn := range hooks {
		if e.closed || e.closing || e.vm != vm || vm.reg.disposed {
			return
		}
		_ = e.runWithQuota(vm, cpu, mem, fmt.Sprintf("event:%s:%d", ev, charID), func(t *rt.Thread) error {
			return callVoid(t, fn, buildArgs(vm)...)
		})
	}
}

func (e *engine) invokeBattleCallback(fn rt.Value, result string, survivorIDs []int) {
	if e.closed || e.closing || e.vm == nil || e.vm.reg == nil || e.vm.reg.disposed {
		return
	}
	vm := e.vm
	cpu, mem := e.callbackLimits()
	_ = e.runWithQuota(vm, cpu, mem, "battle_end_callback", func(t *rt.Thread) error {
		survivors := t.Runtime.NewTable()
		for i, sid := range survivorIDs {
			t.Runtime.SetTable(survivors, rt.IntValue(int64(i+1)), newPlayerValue(vm, e, sid))
		}
		return callVoid(t, fn, rt.StringValue(result), rt.TableValue(survivors))
	})
}

func callVoid(t *rt.Thread, fn rt.Value, args ...rt.Value) error {
	term := rt.NewTerminationWith(t.CurrentCont(), 0, false)
	return rt.Call(t, fn, args, term)
}
