package world

import (
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

// 复制体的目标只照抄本体的敌方槽位：本体下"目标是己方"的指令（给自己用道具、魔法指队友等）时，
// 复制体不能照抄转身打自己人——target 留 -1 让战斗层随机挑敌人。
func TestCloneTargetOwnSide(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "peakpeak", 60, 100)
	id := int(c.ID)
	ene := petEnemy(t, g, 1)
	givePet(t, w, id, ene, 60) // 复制体才有复制宠
	w.Do(func() { w.players[id].pets.Battle = 0 })

	w.ClonePartner(id)

	// 开战斗（敌人只来一只，不还手）
	w.Do(func() {
		target := enemyFighter(w, ene, 30, battle.EnemySlot(0))
		target.Tactics = "gu:1"
		w.startBattleWith(w.players[id], []*battle.Fighter{target}, nil, nil)
	})
	if _, ok := find[*proto.BattleStart](cl.take()); !ok {
		t.Fatal("应开始战斗")
	}

	// 本体这回合的指令目标指己方槽位（比如给自己用道具时 target=自己的人/宠槽位）
	w.Do(func() {
		e := w.players[id]
		if e.fight == nil || e.fight.cmd != nil {
			return
		}
		e.fight.cmd = &battle.Command{Kind: battle.Attack, Target: e.fight.slot + 5} // 打自己宠（己方槽位）
		room := e.fight.room
		w.resolveClones(room) // 直接验证注入结果
		for _, m := range room.members {
			if !isClone(m) || m.fight == nil {
				continue
			}
			for _, cmd := range []*battle.Command{m.fight.cmd, m.fight.petCmd} {
				if cmd == nil {
					continue
				}
				if cmd.Target >= 0 && cmd.Target < 10 {
					t.Fatalf("复制体指令目标 %d 是己方槽位，会打自己人", cmd.Target)
				}
			}
		}
	})
	cl.take()
}
