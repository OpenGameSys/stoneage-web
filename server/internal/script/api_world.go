package script

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/arnodel/golua/lib/base"
	rt "github.com/arnodel/golua/runtime"
)

const (
	defaultAnnounceColor = 4 // yellow
	defaultSearchRadius  = 4
	maxTimerMs           = math.MaxInt64 / int64(time.Millisecond)
)

var reservedAlwaysCommands = map[string]bool{
	"lua":       true,
	"reloadlua": true,
}

// reservedPublicCommands cannot be registered with gm_only = false because top-level /<cmd>
// would collide with native chat (/tell) or built-in GM commands.
var reservedPublicCommands = map[string]bool{
	"tell": true, "lua": true, "reloadlua": true,
	"warp": true, "goto": true, "call": true, "who": true, "bspeed": true, "sprite": true,
	"heal": true, "noenc": true, "encount": true, "announce": true, "setpw": true, "setsecret": true,
	"kick": true, "lv": true, "exp": true, "points": true, "stat": true, "attr": true,
	"charm": true, "dp": true, "trans": true, "tensei": true, "item": true, "gold": true,
	"fame": true, "pet": true, "petlv": true, "petai": true, "war": true, "event": true,
	"fm": true, "town2": true, "town": true, "hp": true, "mp": true, "repair": true,
	"bank": true, "petname": true, "petrank": true, "where": true, "luck": true, "give": true,
	"clearbag": true, "petskill": true, "petdel": true, "learnride": true, "look": true, "mute": true,
}

func installWorldAPI(eng *engine, vm *vmState) {
	r := vm.rt
	sa := rt.NewTable()

	reg := func(tbl *rt.Table, name string, fn rt.GoFunctionFunc, nArgs int, hasEtc bool) {
		gof := r.SetEnvGoFunc(tbl, name, fn, nArgs, hasEtc)
		rt.SolemnlyDeclareCompliance(rt.ComplyCpuSafe|rt.ComplyMemSafe, gof)
	}

	reg(sa, "now", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		return c.PushingNext1(t.Runtime, rt.IntValue(time.Now().Unix())), nil
	}, 0, false)

	reg(sa, "clock_ms", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		return c.PushingNext1(t.Runtime, rt.IntValue(time.Now().UnixMilli())), nil
	}, 0, false)

	// sa.log.{info, warn, error}
	logTbl := rt.NewTable()
	logFn := func(level slog.Level) rt.GoFunctionFunc {
		return func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
			if err := c.Check1Arg(); err != nil {
				return nil, err
			}
			msg, err := base.ToString(t, c.Arg(0))
			if err != nil {
				return nil, err
			}
			eng.logger().Log(context.Background(), level, msg, "source", "lua")
			return c.Next(), nil
		}
	}
	reg(logTbl, "info", logFn(slog.LevelInfo), 1, false)
	reg(logTbl, "warn", logFn(slog.LevelWarn), 1, false)
	reg(logTbl, "error", logFn(slog.LevelError), 1, false)
	r.SetEnv(sa, "log", rt.TableValue(logTbl))

	// sa.on(event, fn)
	reg(sa, "on", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.CheckNArgs(2); err != nil {
			return nil, err
		}
		ev, err := c.StringArg(0)
		if err != nil {
			return nil, err
		}
		switch ev {
		case "login", "logout", "battle_end", "level_up":
		default:
			return nil, fmt.Errorf("unknown event %q", ev)
		}
		if _, ok := c.Arg(1).TryCallable(); !ok {
			return nil, errors.New("#2 must be a function")
		}
		vm.reg.eventHooks[ev] = append(vm.reg.eventHooks[ev], c.Arg(1))
		return c.Next(), nil
	}, 2, false)

	// sa.on_item(item_id, fn)
	reg(sa, "on_item", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.CheckNArgs(2); err != nil {
			return nil, err
		}
		itemID, err := c.IntArg(0)
		if err != nil {
			return nil, err
		}
		if _, ok := c.Arg(1).TryCallable(); !ok {
			return nil, errors.New("#2 must be a function")
		}
		vm.reg.itemHooks[int(itemID)] = c.Arg(1)
		return c.Next(), nil
	}, 2, false)

	// sa.on_command(subcmd, opts_or_fn, fn?)
	reg(sa, "on_command", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.CheckNArgs(2); err != nil {
			return nil, err
		}
		subcmd, err := c.StringArg(0)
		if err != nil {
			return nil, err
		}
		subcmd = strings.TrimPrefix(strings.TrimSpace(subcmd), "/")
		if subcmd == "" || strings.IndexAny(subcmd, " \t\r\n/") >= 0 {
			return nil, errors.New("command name must be a single non-empty token")
		}
		desc := ""
		gmOnly := true
		var fn rt.Value
		if _, ok := c.Arg(1).TryCallable(); ok {
			fn = c.Arg(1)
		} else {
			optsTbl, err := c.TableArg(1)
			if err != nil {
				return nil, err
			}
			if err := c.CheckNArgs(3); err != nil {
				return nil, err
			}
			if _, ok := c.Arg(2).TryCallable(); !ok {
				return nil, errors.New("#3 must be a function")
			}
			fn = c.Arg(2)
			if dv := optsTbl.Get(rt.StringValue("desc")); !dv.IsNil() {
				s, err := base.ToString(t, dv)
				if err != nil {
					return nil, err
				}
				desc = s
			}
			if gv := optsTbl.Get(rt.StringValue("gm_only")); !gv.IsNil() {
				gmOnly = rt.Truth(gv)
			}
		}
		lower := strings.ToLower(subcmd)
		if reservedAlwaysCommands[lower] {
			return nil, fmt.Errorf("command %q is reserved", subcmd)
		}
		if !gmOnly && reservedPublicCommands[lower] {
			return nil, fmt.Errorf("public command /%s conflicts with a built-in command", subcmd)
		}
		vm.reg.registerCommand(subcmd, desc, gmOnly, fn)
		return c.Next(), nil
	}, 3, false)

	// sa.on_unload(fn)
	reg(sa, "on_unload", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.Check1Arg(); err != nil {
			return nil, err
		}
		if _, ok := c.Arg(0).TryCallable(); !ok {
			return nil, errors.New("#1 must be a function")
		}
		vm.reg.unloadHooks = append(vm.reg.unloadHooks, c.Arg(0))
		return c.Next(), nil
	}, 1, false)

	// sa.after(ms, fn) -> timer_id
	reg(sa, "after", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.CheckNArgs(2); err != nil {
			return nil, err
		}
		ms, err := c.IntArg(0)
		if err != nil {
			return nil, err
		}
		if ms < 0 {
			ms = 0
		} else if ms > maxTimerMs {
			ms = maxTimerMs
		}
		if _, ok := c.Arg(1).TryCallable(); !ok {
			return nil, errors.New("#2 must be a function")
		}
		id := vm.reg.addTimer(time.Duration(ms)*time.Millisecond, false, eng.currentNow(), c.Arg(1))
		return c.PushingNext1(t.Runtime, rt.IntValue(int64(id))), nil
	}, 2, false)

	// sa.every(ms, fn) -> timer_id
	reg(sa, "every", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.CheckNArgs(2); err != nil {
			return nil, err
		}
		ms, err := c.IntArg(0)
		if err != nil {
			return nil, err
		}
		if ms <= 0 {
			return nil, errors.New("interval must be > 0 ms")
		}
		if ms > maxTimerMs {
			ms = maxTimerMs
		}
		if _, ok := c.Arg(1).TryCallable(); !ok {
			return nil, errors.New("#2 must be a function")
		}
		id := vm.reg.addTimer(time.Duration(ms)*time.Millisecond, true, eng.currentNow(), c.Arg(1))
		return c.PushingNext1(t.Runtime, rt.IntValue(int64(id))), nil
	}, 2, false)

	// sa.cancel_timer(timer_id)
	reg(sa, "cancel_timer", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.Check1Arg(); err != nil {
			return nil, err
		}
		id, err := c.IntArg(0)
		if err != nil {
			return nil, err
		}
		ok := vm.reg.cancelTimer(int(id))
		return c.PushingNext1(t.Runtime, rt.BoolValue(ok)), nil
	}, 1, false)

	// sa.world.*
	worldTbl := rt.NewTable()

	reg(worldTbl, "line_name", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		return c.PushingNext1(t.Runtime, rt.StringValue(eng.host.LineName())), nil
	}, 0, false)

	reg(worldTbl, "announce", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.Check1Arg(); err != nil {
			return nil, err
		}
		text, err := c.StringArg(0)
		if err != nil {
			return nil, err
		}
		color := defaultAnnounceColor
		if c.NArgs() >= 2 && !c.Arg(1).IsNil() {
			cv, err := c.IntArg(1)
			if err != nil {
				return nil, err
			}
			color = int(cv)
		}
		eng.host.Announce(text, color)
		return c.Next(), nil
	}, 2, false)

	reg(worldTbl, "online_players", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		ids := eng.host.OnlinePlayerIDs()
		tbl := t.Runtime.NewTable()
		for i, id := range ids {
			t.Runtime.SetTable(tbl, rt.IntValue(int64(i+1)), newPlayerValue(vm, eng, id))
		}
		return c.PushingNext1(t.Runtime, rt.TableValue(tbl)), nil
	}, 0, false)

	reg(worldTbl, "find_player", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.Check1Arg(); err != nil {
			return nil, err
		}
		var query string
		if n, ok := rt.ToInt(c.Arg(0)); ok {
			query = strconv.FormatInt(n, 10)
		} else {
			s, err := c.StringArg(0)
			if err != nil {
				return nil, err
			}
			query = s
		}
		charID, ok := eng.host.FindPlayer(query)
		if !ok {
			return c.PushingNext1(t.Runtime, rt.NilValue), nil
		}
		return c.PushingNext1(t.Runtime, newPlayerValue(vm, eng, charID)), nil
	}, 1, false)

	reg(worldTbl, "find_free_tile", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.CheckNArgs(3); err != nil {
			return nil, err
		}
		floor, err := c.IntArg(0)
		if err != nil {
			return nil, err
		}
		x, err := c.IntArg(1)
		if err != nil {
			return nil, err
		}
		y, err := c.IntArg(2)
		if err != nil {
			return nil, err
		}
		radius := defaultSearchRadius
		if c.NArgs() >= 4 && !c.Arg(3).IsNil() {
			rv, err := c.IntArg(3)
			if err != nil {
				return nil, err
			}
			radius = int(rv)
		}
		fx, fy, ok := eng.host.FindFreeTile(int(floor), int(x), int(y), radius)
		if !ok {
			return c.PushingNext1(t.Runtime, rt.NilValue), nil
		}
		return c.PushingNext(t.Runtime, rt.IntValue(int64(fx)), rt.IntValue(int64(fy))), nil
	}, 4, false)

	reg(worldTbl, "spawn_npc", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.Check1Arg(); err != nil {
			return nil, err
		}
		opts, err := c.TableArg(0)
		if err != nil {
			return nil, err
		}
		name, ok := opts.Get(rt.StringValue("name")).TryString()
		if !ok || name == "" {
			return nil, errors.New("spawn_npc: name must be a non-empty string")
		}
		sprite, ok := rt.ToInt(opts.Get(rt.StringValue("sprite")))
		if !ok {
			return nil, errors.New("spawn_npc: sprite must be an integer")
		}
		floor, ok := rt.ToInt(opts.Get(rt.StringValue("floor")))
		if !ok {
			return nil, errors.New("spawn_npc: floor must be an integer")
		}
		x, ok := rt.ToInt(opts.Get(rt.StringValue("x")))
		if !ok {
			return nil, errors.New("spawn_npc: x must be an integer")
		}
		y, ok := rt.ToInt(opts.Get(rt.StringValue("y")))
		if !ok {
			return nil, errors.New("spawn_npc: y must be an integer")
		}
		dir := 0
		if dv := opts.Get(rt.StringValue("dir")); !dv.IsNil() {
			di, ok := rt.ToInt(dv)
			if !ok {
				return nil, errors.New("spawn_npc: dir must be an integer")
			}
			dir = int(di)
		}

		npcID, err := eng.host.SpawnNPC(NpcSpec{
			Name:   name,
			Sprite: int(sprite),
			Floor:  int(floor),
			X:      int(x),
			Y:      int(y),
			Dir:    dir,
		})
		if err != nil {
			return nil, err
		}
		vm.reg.registerNPC(npcID)
		return c.PushingNext1(t.Runtime, newNpcValue(vm, eng, vm.reg, npcID)), nil
	}, 1, false)

	r.SetEnv(sa, "world", rt.TableValue(worldTbl))

	// sa.kv.{get, set}
	kvTbl := rt.NewTable()

	reg(kvTbl, "get", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.Check1Arg(); err != nil {
			return nil, err
		}
		key, err := c.StringArg(0)
		if err != nil {
			return nil, err
		}
		val := eng.host.GetKV(key)
		if val == "" {
			return c.PushingNext1(t.Runtime, rt.NilValue), nil
		}
		return c.PushingNext1(t.Runtime, rt.StringValue(val)), nil
	}, 1, false)

	reg(kvTbl, "set", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.CheckNArgs(2); err != nil {
			return nil, err
		}
		key, err := c.StringArg(0)
		if err != nil {
			return nil, err
		}
		valStr := ""
		if !c.Arg(1).IsNil() {
			s, err := base.ToString(t, c.Arg(1))
			if err != nil {
				return nil, err
			}
			valStr = s
		}
		eng.host.SetKV(key, valStr)
		return c.Next(), nil
	}, 2, false)

	r.SetEnv(sa, "kv", rt.TableValue(kvTbl))

	r.SetEnv(r.GlobalEnv(), "sa", rt.TableValue(sa))
}
