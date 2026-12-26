package script

import (
	"errors"
	"fmt"

	"github.com/arnodel/golua/lib/base"
	rt "github.com/arnodel/golua/runtime"
)

const defaultSysMsgColor = 4 // yellow

func buildPlayerMeta(r *rt.Runtime) *rt.Table {
	methods := rt.NewTable()
	meta := rt.NewTable()
	r.SetEnv(meta, "__name", rt.StringValue("Player"))
	r.SetEnv(meta, "__index", rt.TableValue(methods))

	reg := func(name string, fn rt.GoFunctionFunc, nArgs int, hasEtc bool) {
		gof := r.SetEnvGoFunc(methods, name, fn, nArgs, hasEtc)
		rt.SolemnlyDeclareCompliance(rt.ComplyCpuSafe|rt.ComplyMemSafe, gof)
	}

	reg("is_online", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		ph, err := getPlayerArg(c)
		if err != nil {
			return nil, err
		}
		return c.PushingNext1(t.Runtime, rt.BoolValue(ph.isOnline())), nil
	}, 1, false)

	reg("id", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		ph, err := getPlayerArg(c)
		if err != nil {
			return nil, err
		}
		if !ph.isOnline() {
			return c.PushingNext1(t.Runtime, rt.NilValue), nil
		}
		return c.PushingNext1(t.Runtime, rt.IntValue(int64(ph.charID))), nil
	}, 1, false)

	reg("name", playerSnapString(func(s PlayerSnapshot) string { return s.Name }), 1, false)
	reg("account", playerSnapString(func(s PlayerSnapshot) string { return s.Account }), 1, false)
	reg("is_gm", playerSnapBool(func(s PlayerSnapshot) bool { return s.IsGM }), 1, false)
	reg("level", playerSnapInt(func(s PlayerSnapshot) int { return s.Level }), 1, false)
	reg("trans", playerSnapInt(func(s PlayerSnapshot) int { return s.Trans }), 1, false)
	reg("gold", playerSnapInt(func(s PlayerSnapshot) int { return s.Gold }), 1, false)
	reg("fame", playerSnapInt(func(s PlayerSnapshot) int { return s.Fame }), 1, false)
	reg("in_battle", playerSnapBool(func(s PlayerSnapshot) bool { return s.InBattle }), 1, false)

	reg("pos", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		ph, err := getPlayerArg(c)
		if err != nil {
			return nil, err
		}
		if !ph.isOnline() {
			return c.PushingNext1(t.Runtime, rt.NilValue), nil
		}
		snap, ok := ph.eng.host.PlayerSnapshot(ph.charID)
		if !ok {
			return c.PushingNext1(t.Runtime, rt.NilValue), nil
		}
		return c.PushingNext(t.Runtime,
			rt.IntValue(int64(snap.Floor)),
			rt.IntValue(int64(snap.X)),
			rt.IntValue(int64(snap.Y)),
			rt.IntValue(int64(snap.Dir)),
		), nil
	}, 1, false)

	reg("sys_msg", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.CheckNArgs(2); err != nil {
			return nil, err
		}
		ph, err := getPlayerArg(c)
		if err != nil {
			return nil, err
		}
		text, err := c.StringArg(1)
		if err != nil {
			return nil, err
		}
		color := defaultSysMsgColor
		if c.NArgs() >= 3 && !c.Arg(2).IsNil() {
			cv, err := c.IntArg(2)
			if err != nil {
				return nil, err
			}
			color = int(cv)
		}
		if !ph.isOnline() {
			return c.PushingNext1(t.Runtime, rt.NilValue), nil
		}
		ph.eng.host.SysMsg(ph.charID, text, color)
		return c.PushingNext1(t.Runtime, rt.BoolValue(true)), nil
	}, 3, false)

	reg("warp", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.CheckNArgs(4); err != nil {
			return nil, err
		}
		ph, err := getPlayerArg(c)
		if err != nil {
			return nil, err
		}
		floor, err := c.IntArg(1)
		if err != nil {
			return nil, err
		}
		x, err := c.IntArg(2)
		if err != nil {
			return nil, err
		}
		y, err := c.IntArg(3)
		if err != nil {
			return nil, err
		}
		dir := 0
		if c.NArgs() >= 5 && !c.Arg(4).IsNil() {
			dv, err := c.IntArg(4)
			if err != nil {
				return nil, err
			}
			dir = int(dv)
		}
		if !ph.isOnline() {
			return c.PushingNext1(t.Runtime, rt.BoolValue(false)), nil
		}
		ok := ph.eng.host.Warp(ph.charID, int(floor), int(x), int(y), dir)
		return c.PushingNext1(t.Runtime, rt.BoolValue(ok)), nil
	}, 5, false)

	reg("heal", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		ph, err := getPlayerArg(c)
		if err != nil {
			return nil, err
		}
		if !ph.isOnline() {
			return c.PushingNext1(t.Runtime, rt.BoolValue(false)), nil
		}
		return c.PushingNext1(t.Runtime, rt.BoolValue(ph.eng.host.Heal(ph.charID))), nil
	}, 1, false)

	reg("add_gold", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.CheckNArgs(2); err != nil {
			return nil, err
		}
		ph, err := getPlayerArg(c)
		if err != nil {
			return nil, err
		}
		delta, err := c.IntArg(1)
		if err != nil {
			return nil, err
		}
		if !ph.isOnline() {
			return c.PushingNext1(t.Runtime, rt.BoolValue(false)), nil
		}
		return c.PushingNext1(t.Runtime, rt.BoolValue(ph.eng.host.AddGold(ph.charID, int(delta)))), nil
	}, 2, false)

	reg("add_exp", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.CheckNArgs(2); err != nil {
			return nil, err
		}
		ph, err := getPlayerArg(c)
		if err != nil {
			return nil, err
		}
		amount, err := c.IntArg(1)
		if err != nil {
			return nil, err
		}
		if !ph.isOnline() {
			return c.PushingNext1(t.Runtime, rt.NilValue), nil
		}
		gained := ph.eng.host.AddExp(ph.charID, int(amount))
		return c.PushingNext1(t.Runtime, rt.IntValue(int64(gained))), nil
	}, 2, false)

	reg("add_fame", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.CheckNArgs(2); err != nil {
			return nil, err
		}
		ph, err := getPlayerArg(c)
		if err != nil {
			return nil, err
		}
		delta, err := c.IntArg(1)
		if err != nil {
			return nil, err
		}
		if !ph.isOnline() {
			return c.PushingNext1(t.Runtime, rt.BoolValue(false)), nil
		}
		return c.PushingNext1(t.Runtime, rt.BoolValue(ph.eng.host.AddFame(ph.charID, int(delta)))), nil
	}, 2, false)

	reg("give_item", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.CheckNArgs(2); err != nil {
			return nil, err
		}
		ph, err := getPlayerArg(c)
		if err != nil {
			return nil, err
		}
		itemID, err := c.IntArg(1)
		if err != nil {
			return nil, err
		}
		count := 1
		if c.NArgs() >= 3 && !c.Arg(2).IsNil() {
			cv, err := c.IntArg(2)
			if err != nil {
				return nil, err
			}
			count = int(cv)
		}
		if !ph.isOnline() {
			return c.PushingNext1(t.Runtime, rt.NilValue), nil
		}
		given := ph.eng.host.GiveItem(ph.charID, int(itemID), count)
		return c.PushingNext1(t.Runtime, rt.IntValue(int64(given))), nil
	}, 3, false)

	reg("has_item", playerItemBool(func(h Host, charID, itemID, count int) bool {
		return h.HasItem(charID, itemID, count)
	}), 3, false)

	reg("take_item", playerItemBool(func(h Host, charID, itemID, count int) bool {
		return h.TakeItem(charID, itemID, count)
	}), 3, false)

	reg("consume_slot", playerItemBool(func(h Host, charID, slot, count int) bool {
		return h.ConsumeSlot(charID, slot, count)
	}), 3, false)

	reg("give_pet", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.CheckNArgs(2); err != nil {
			return nil, err
		}
		ph, err := getPlayerArg(c)
		if err != nil {
			return nil, err
		}
		enemyID, err := c.IntArg(1)
		if err != nil {
			return nil, err
		}
		level := 0
		if c.NArgs() >= 3 && !c.Arg(2).IsNil() {
			lv, err := c.IntArg(2)
			if err != nil {
				return nil, err
			}
			level = int(lv)
		}
		if !ph.isOnline() {
			return c.PushingNext1(t.Runtime, rt.BoolValue(false)), nil
		}
		ok := ph.eng.host.GivePet(ph.charID, int(enemyID), level)
		return c.PushingNext1(t.Runtime, rt.BoolValue(ok)), nil
	}, 3, false)

	reg("get_data", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.CheckNArgs(2); err != nil {
			return nil, err
		}
		ph, err := getPlayerArg(c)
		if err != nil {
			return nil, err
		}
		key, err := c.StringArg(1)
		if err != nil {
			return nil, err
		}
		if !ph.isOnline() {
			return c.PushingNext1(t.Runtime, rt.NilValue), nil
		}
		val := ph.eng.host.GetCharData(ph.charID, key)
		if val == "" {
			return c.PushingNext1(t.Runtime, rt.NilValue), nil
		}
		return c.PushingNext1(t.Runtime, rt.StringValue(val)), nil
	}, 2, false)

	reg("set_data", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.CheckNArgs(3); err != nil {
			return nil, err
		}
		ph, err := getPlayerArg(c)
		if err != nil {
			return nil, err
		}
		key, err := c.StringArg(1)
		if err != nil {
			return nil, err
		}
		if !ph.isOnline() {
			return c.PushingNext1(t.Runtime, rt.NilValue), nil
		}
		valStr := ""
		if !c.Arg(2).IsNil() {
			s, err := base.ToString(t, c.Arg(2))
			if err != nil {
				return nil, err
			}
			valStr = s
		}
		ph.eng.host.SetCharData(ph.charID, key, valStr)
		return c.PushingNext1(t.Runtime, rt.BoolValue(true)), nil
	}, 3, false)

	reg("alert", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.CheckNArgs(2); err != nil {
			return nil, err
		}
		ph, err := getPlayerArg(c)
		if err != nil {
			return nil, err
		}
		text, err := c.StringArg(1)
		if err != nil {
			return nil, err
		}
		fn := rt.NilValue
		if c.NArgs() >= 3 && !c.Arg(2).IsNil() {
			if _, ok := c.Arg(2).TryCallable(); !ok {
				return nil, errors.New("#3 must be a function")
			}
			fn = c.Arg(2)
		}
		ok := ph.openWindow(WindowSpec{Kind: WindowAlert, Title: text}, nil, fn)
		return c.PushingNext1(t.Runtime, rt.BoolValue(ok)), nil
	}, 3, false)

	reg("confirm", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.CheckNArgs(3); err != nil {
			return nil, err
		}
		ph, err := getPlayerArg(c)
		if err != nil {
			return nil, err
		}
		text, err := c.StringArg(1)
		if err != nil {
			return nil, err
		}
		if _, ok := c.Arg(2).TryCallable(); !ok {
			return nil, errors.New("#3 must be a function")
		}
		ok := ph.openWindow(WindowSpec{Kind: WindowConfirm, Title: text}, nil, c.Arg(2))
		return c.PushingNext1(t.Runtime, rt.BoolValue(ok)), nil
	}, 3, false)

	reg("select", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.CheckNArgs(4); err != nil {
			return nil, err
		}
		ph, err := getPlayerArg(c)
		if err != nil {
			return nil, err
		}
		title, err := c.StringArg(1)
		if err != nil {
			return nil, err
		}
		optsTbl, err := c.TableArg(2)
		if err != nil {
			return nil, err
		}
		if _, ok := c.Arg(3).TryCallable(); !ok {
			return nil, errors.New("#4 must be a function")
		}
		n := optsTbl.Len()
		options := make([]string, 0, n)
		for i := int64(1); i <= n; i++ {
			v := optsTbl.Get(rt.IntValue(i))
			if v.IsNil() {
				break
			}
			s, err := base.ToString(t, v)
			if err != nil {
				return nil, err
			}
			options = append(options, s)
		}
		ok := ph.openWindow(WindowSpec{Kind: WindowSelect, Title: title, Options: options}, options, c.Arg(3))
		return c.PushingNext1(t.Runtime, rt.BoolValue(ok)), nil
	}, 4, false)

	reg("input", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.CheckNArgs(3); err != nil {
			return nil, err
		}
		ph, err := getPlayerArg(c)
		if err != nil {
			return nil, err
		}
		prompt, err := c.StringArg(1)
		if err != nil {
			return nil, err
		}
		var wide bool
		var fn rt.Value
		if _, ok := c.Arg(2).TryCallable(); ok {
			fn = c.Arg(2)
		} else {
			optsTbl, err := c.TableArg(2)
			if err != nil {
				return nil, err
			}
			if err := c.CheckNArgs(4); err != nil {
				return nil, err
			}
			wide = rt.Truth(optsTbl.Get(rt.StringValue("wide")))
			if _, ok := c.Arg(3).TryCallable(); !ok {
				return nil, errors.New("#4 must be a function")
			}
			fn = c.Arg(3)
		}
		ok := ph.openWindow(WindowSpec{Kind: WindowInput, Title: prompt, Wide: wide}, nil, fn)
		return c.PushingNext1(t.Runtime, rt.BoolValue(ok)), nil
	}, 4, false)

	reg("start_battle", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.CheckNArgs(2); err != nil {
			return nil, err
		}
		ph, err := getPlayerArg(c)
		if err != nil {
			return nil, err
		}
		specTbl, err := c.TableArg(1)
		if err != nil {
			return nil, err
		}
		fn := rt.NilValue
		if c.NArgs() >= 3 && !c.Arg(2).IsNil() {
			if _, ok := c.Arg(2).TryCallable(); !ok {
				return nil, errors.New("#3 must be a function")
			}
			fn = c.Arg(2)
		}

		enemiesVal := specTbl.Get(rt.StringValue("enemies"))
		enemiesTbl, ok := enemiesVal.TryTable()
		if !ok {
			return nil, errors.New("spec.enemies must be a table")
		}
		n := enemiesTbl.Len()
		enemies := make([]EnemySpec, 0, n)
		for i := int64(1); i <= n; i++ {
			ev := enemiesTbl.Get(rt.IntValue(i))
			et, ok := ev.TryTable()
			if !ok {
				return nil, fmt.Errorf("spec.enemies[%d] must be a table", i)
			}
			idVal := et.Get(rt.StringValue("id"))
			idInt, ok := rt.ToInt(idVal)
			if !ok {
				return nil, fmt.Errorf("spec.enemies[%d].id must be an integer", i)
			}
			var lvl int
			if lvVal := et.Get(rt.StringValue("level")); !lvVal.IsNil() {
				lvInt, ok := rt.ToInt(lvVal)
				if !ok {
					return nil, fmt.Errorf("spec.enemies[%d].level must be an integer", i)
				}
				lvl = int(lvInt)
			}
			enemies = append(enemies, EnemySpec{ID: int(idInt), Level: lvl})
		}

		var npcID int
		if npcVal := specTbl.Get(rt.StringValue("npc")); !npcVal.IsNil() {
			ud, ok := npcVal.TryUserData()
			if !ok {
				return nil, errors.New("spec.npc must be an Npc handle")
			}
			nh, ok := ud.Value().(*npcHandle)
			if !ok {
				return nil, errors.New("spec.npc must be an Npc handle")
			}
			if !nh.isValid() {
				return c.PushingNext(t.Runtime, rt.BoolValue(false), rt.StringValue("stale npc handle")), nil
			}
			npcID = nh.npcID
		}

		if !ph.isActive() || !ph.isOnline() {
			return c.PushingNext1(t.Runtime, rt.BoolValue(false)), nil
		}

		capturedReg := ph.reg

		var onEnd func(result string, survivorIDs []int)
		if !fn.IsNil() {
			onEnd = func(result string, survivorIDs []int) {
				if ph.eng.closed || ph.eng.closing || ph.eng.vm == nil || ph.eng.vm.reg != capturedReg || capturedReg.disposed {
					return
				}
				ph.eng.invokeBattleCallback(fn, result, survivorIDs)
			}
		}

		if err := ph.eng.host.StartBattle(ph.charID, BattleSpec{NpcID: npcID, Enemies: enemies}, onEnd); err != nil {
			return c.PushingNext(t.Runtime, rt.BoolValue(false), rt.StringValue(err.Error())), nil
		}
		return c.PushingNext1(t.Runtime, rt.BoolValue(true)), nil
	}, 3, false)

	tostring := r.SetEnvGoFunc(meta, "__tostring", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		ph, err := getPlayerArg(c)
		if err != nil {
			return nil, err
		}
		return c.PushingNext1(t.Runtime, rt.StringValue(fmt.Sprintf("Player(%d)", ph.charID))), nil
	}, 1, false)
	rt.SolemnlyDeclareCompliance(rt.ComplyCpuSafe|rt.ComplyMemSafe, tostring)

	return meta
}

func (ph *playerHandle) openWindow(spec WindowSpec, options []string, fn rt.Value) bool {
	if !ph.isActive() || !ph.isOnline() {
		return false
	}
	if ph.charID == ph.eng.activeDialogCharID {
		spec.NpcID = ph.eng.activeDialogNpcID
	}
	tok := ph.eng.allocWindowToken()
	ph.reg.registerWindow(tok, ph.charID, spec.NpcID, spec.Kind, options, fn)
	spec.Token = tok
	if err := ph.eng.host.SendWindow(ph.charID, spec); err != nil {
		ph.reg.cancelWindow(ph.charID, tok)
		return false
	}
	return true
}

func playerSnapString(get func(PlayerSnapshot) string) rt.GoFunctionFunc {
	return func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		ph, err := getPlayerArg(c)
		if err != nil {
			return nil, err
		}
		if !ph.isOnline() {
			return c.PushingNext1(t.Runtime, rt.NilValue), nil
		}
		snap, ok := ph.eng.host.PlayerSnapshot(ph.charID)
		if !ok {
			return c.PushingNext1(t.Runtime, rt.NilValue), nil
		}
		return c.PushingNext1(t.Runtime, rt.StringValue(get(snap))), nil
	}
}

func playerSnapInt(get func(PlayerSnapshot) int) rt.GoFunctionFunc {
	return func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		ph, err := getPlayerArg(c)
		if err != nil {
			return nil, err
		}
		if !ph.isOnline() {
			return c.PushingNext1(t.Runtime, rt.NilValue), nil
		}
		snap, ok := ph.eng.host.PlayerSnapshot(ph.charID)
		if !ok {
			return c.PushingNext1(t.Runtime, rt.NilValue), nil
		}
		return c.PushingNext1(t.Runtime, rt.IntValue(int64(get(snap)))), nil
	}
}

func playerSnapBool(get func(PlayerSnapshot) bool) rt.GoFunctionFunc {
	return func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		ph, err := getPlayerArg(c)
		if err != nil {
			return nil, err
		}
		if !ph.isOnline() {
			return c.PushingNext1(t.Runtime, rt.BoolValue(false)), nil
		}
		snap, ok := ph.eng.host.PlayerSnapshot(ph.charID)
		if !ok {
			return c.PushingNext1(t.Runtime, rt.BoolValue(false)), nil
		}
		return c.PushingNext1(t.Runtime, rt.BoolValue(get(snap))), nil
	}
}

func playerItemBool(fn func(h Host, charID, idOrSlot, count int) bool) rt.GoFunctionFunc {
	return func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.CheckNArgs(2); err != nil {
			return nil, err
		}
		ph, err := getPlayerArg(c)
		if err != nil {
			return nil, err
		}
		idOrSlot, err := c.IntArg(1)
		if err != nil {
			return nil, err
		}
		count := 1
		if c.NArgs() >= 3 && !c.Arg(2).IsNil() {
			cv, err := c.IntArg(2)
			if err != nil {
				return nil, err
			}
			count = int(cv)
		}
		if !ph.isOnline() {
			return c.PushingNext1(t.Runtime, rt.BoolValue(false)), nil
		}
		return c.PushingNext1(t.Runtime, rt.BoolValue(fn(ph.eng.host, ph.charID, int(idOrSlot), count))), nil
	}
}

func buildNpcMeta(r *rt.Runtime) *rt.Table {
	methods := rt.NewTable()
	meta := rt.NewTable()
	r.SetEnv(meta, "__name", rt.StringValue("Npc"))
	r.SetEnv(meta, "__index", rt.TableValue(methods))

	reg := func(name string, fn rt.GoFunctionFunc, nArgs int, hasEtc bool) {
		gof := r.SetEnvGoFunc(methods, name, fn, nArgs, hasEtc)
		rt.SolemnlyDeclareCompliance(rt.ComplyCpuSafe|rt.ComplyMemSafe, gof)
	}

	reg("id", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		nh, err := getNpcArg(c)
		if err != nil {
			return nil, err
		}
		if !nh.isValid() {
			return staleNpcResult(t, c)
		}
		return c.PushingNext1(t.Runtime, rt.IntValue(int64(nh.npcID))), nil
	}, 1, false)

	reg("is_valid", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		nh, err := getNpcArg(c)
		if err != nil {
			return nil, err
		}
		return c.PushingNext1(t.Runtime, rt.BoolValue(nh.isValid())), nil
	}, 1, false)

	reg("pos", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		nh, err := getNpcArg(c)
		if err != nil {
			return nil, err
		}
		if !nh.isValid() {
			return staleNpcResult(t, c)
		}
		pos, ok := nh.eng.host.NpcPos(nh.npcID)
		if !ok {
			return staleNpcResult(t, c)
		}
		return c.PushingNext(t.Runtime,
			rt.IntValue(int64(pos.Floor)),
			rt.IntValue(int64(pos.X)),
			rt.IntValue(int64(pos.Y)),
			rt.IntValue(int64(pos.Dir)),
		), nil
	}, 1, false)

	reg("say", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.CheckNArgs(2); err != nil {
			return nil, err
		}
		nh, err := getNpcArg(c)
		if err != nil {
			return nil, err
		}
		text, err := c.StringArg(1)
		if err != nil {
			return nil, err
		}
		if !nh.isValid() {
			return staleNpcResult(t, c)
		}
		nh.eng.host.NpcSay(nh.npcID, text)
		return c.PushingNext1(t.Runtime, rt.BoolValue(true)), nil
	}, 2, false)

	reg("move", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.CheckNArgs(4); err != nil {
			return nil, err
		}
		nh, err := getNpcArg(c)
		if err != nil {
			return nil, err
		}
		floor, err := c.IntArg(1)
		if err != nil {
			return nil, err
		}
		x, err := c.IntArg(2)
		if err != nil {
			return nil, err
		}
		y, err := c.IntArg(3)
		if err != nil {
			return nil, err
		}
		dir := 0
		if c.NArgs() >= 5 && !c.Arg(4).IsNil() {
			dv, err := c.IntArg(4)
			if err != nil {
				return nil, err
			}
			dir = int(dv)
		}
		if !nh.isValid() {
			return staleNpcResult(t, c)
		}
		ok := nh.eng.host.MoveNPC(nh.npcID, int(floor), int(x), int(y), dir)
		return c.PushingNext1(t.Runtime, rt.BoolValue(ok)), nil
	}, 5, false)

	reg("step", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.CheckNArgs(2); err != nil {
			return nil, err
		}
		nh, err := getNpcArg(c)
		if err != nil {
			return nil, err
		}
		dir, err := c.IntArg(1)
		if err != nil {
			return nil, err
		}
		if !nh.isValid() {
			return staleNpcResult(t, c)
		}
		ok := nh.eng.host.StepNPC(nh.npcID, int(dir))
		return c.PushingNext1(t.Runtime, rt.BoolValue(ok)), nil
	}, 2, false)

	reg("turn", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.CheckNArgs(2); err != nil {
			return nil, err
		}
		nh, err := getNpcArg(c)
		if err != nil {
			return nil, err
		}
		dir, err := c.IntArg(1)
		if err != nil {
			return nil, err
		}
		if !nh.isValid() {
			return staleNpcResult(t, c)
		}
		ok := nh.eng.host.TurnNPC(nh.npcID, int(dir))
		return c.PushingNext1(t.Runtime, rt.BoolValue(ok)), nil
	}, 2, false)

	reg("roam", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		nh, err := getNpcArg(c)
		if err != nil {
			return nil, err
		}
		radius := 0
		if c.NArgs() >= 2 && !c.Arg(1).IsNil() {
			rv, err := c.IntArg(1)
			if err != nil {
				return nil, err
			}
			radius = int(rv)
		}
		anchorX, anchorY := -1, -1
		hasAX := c.NArgs() >= 3 && !c.Arg(2).IsNil()
		hasAY := c.NArgs() >= 4 && !c.Arg(3).IsNil()
		if hasAX != hasAY {
			return nil, errors.New("roam requires both anchor_x and anchor_y when specifying custom anchor")
		}
		if hasAX {
			ax, err := c.IntArg(2)
			if err != nil {
				return nil, err
			}
			ay, err := c.IntArg(3)
			if err != nil {
				return nil, err
			}
			anchorX, anchorY = int(ax), int(ay)
		}
		if !nh.isValid() {
			return staleNpcResult(t, c)
		}
		ok := nh.eng.host.RoamNPC(nh.npcID, anchorX, anchorY, radius)
		return c.PushingNext1(t.Runtime, rt.BoolValue(ok)), nil
	}, 4, false)

	reg("despawn", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		nh, err := getNpcArg(c)
		if err != nil {
			return nil, err
		}
		if !nh.isValid() {
			return staleNpcResult(t, c)
		}
		nh.reg.markNPCDespawned(nh.npcID)
		nh.eng.host.DespawnNPC(nh.npcID)
		return c.PushingNext1(t.Runtime, rt.BoolValue(true)), nil
	}, 1, false)

	reg("in_battle", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		nh, err := getNpcArg(c)
		if err != nil {
			return nil, err
		}
		if !nh.isValid() {
			return c.PushingNext1(t.Runtime, rt.BoolValue(false)), nil
		}
		return c.PushingNext1(t.Runtime, rt.BoolValue(nh.eng.host.NpcInBattle(nh.npcID))), nil
	}, 1, false)

	reg("on_talk", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		if err := c.CheckNArgs(2); err != nil {
			return nil, err
		}
		nh, err := getNpcArg(c)
		if err != nil {
			return nil, err
		}
		if !c.Arg(1).IsNil() {
			if _, ok := c.Arg(1).TryCallable(); !ok {
				return nil, errors.New("#2 must be a function")
			}
		}
		if !nh.isValid() {
			return staleNpcResult(t, c)
		}
		nh.reg.npcs[nh.npcID].onTalk = c.Arg(1)
		return c.PushingNext1(t.Runtime, rt.BoolValue(true)), nil
	}, 2, false)

	tostring := r.SetEnvGoFunc(meta, "__tostring", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		nh, err := getNpcArg(c)
		if err != nil {
			return nil, err
		}
		return c.PushingNext1(t.Runtime, rt.StringValue(fmt.Sprintf("Npc(%d, gen=%d)", nh.npcID, nh.gen))), nil
	}, 1, false)
	rt.SolemnlyDeclareCompliance(rt.ComplyCpuSafe|rt.ComplyMemSafe, tostring)

	return meta
}
