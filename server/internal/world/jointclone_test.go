package world

import (
	"fmt"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

// 强力伴侣合击：本体普攻 + 复制体（人 + 宠）注入指令后，应产出 joint >= 2 的合击事件。
func TestCloneJoint(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "peakpeak", 60, 100)
	id := int(c.ID)
	ene := petEnemy(t, g, 1)
	givePet(t, w, id, ene, 60) // 复制体才有复制宠
	w.Do(func() { w.players[id].pets.Battle = 0 }) // 设为出战

	// 召唤强力伴侣（没队伍：本体当队长 + 4 个复制体）
	w.ClonePartner(id)
	w.Do(func() {
		e := w.players[id]
		t.Logf("召唤后：party=%v clones=%d petBattle=%d", e.party != nil, len(w.partyClones(e)), e.pets.Battle)
	})

	// 开战斗（敌人只来一只：EnemySlot(0)=15）
	w.Do(func() {
		target := enemyFighter(w, ene, 30, battle.EnemySlot(0))
		target.Tactics = "gu:1" // 敌人不还手
		w.startBattleWith(w.players[id], []*battle.Fighter{target}, nil, nil)
	})
	if _, ok := find[*proto.BattleStart](cl.take()); !ok {
		t.Fatal("应开始战斗")
	}

	nJoint := 0
	diag := ""
	for turn := 0; turn < 20 && nJoint == 0; turn++ {
		w.Do(func() {
			e := w.players[id]
			if e.fight == nil || e.fight.cmd != nil {
				return
			}
			// 本体普攻 15 号位；本体宠物也普攻同一目标
			e.fight.cmd = &battle.Command{Kind: battle.Attack, Target: 15}
			if e.fight.pet >= 0 && e.fight.b.F[e.fight.slot+5] != nil && e.fight.b.F[e.fight.slot+5].Alive() {
				e.fight.petCmd = &battle.Command{Kind: battle.Attack, Target: 15}
			}
			room := e.fight.room
			w.tryResolve(room)
			diag = fmt.Sprintf("members=%d ", len(room.members))
			for _, m := range room.members {
				diag += fmt.Sprintf("[id=%d name=%s clone=%v]", m.id, m.name, isClone(m))
			}
			for _, m := range room.members {
				if isClone(m) {
					diag += fmt.Sprintf("[clone slot=%d fight=%v", m.id, m.fight != nil)
					if m.fight != nil {
						diag += fmt.Sprintf(" fslot=%d alive=%v cmd=%v", m.fight.slot, m.fight.b.F[m.fight.slot].Alive(), m.fight.cmd != nil)
						if m.fight.cmd != nil {
							diag += fmt.Sprintf(" target=%d kind=%s", m.fight.cmd.Target, m.fight.cmd.Kind)
						}
					}
					diag += "]"
				}
			}
		})
		t.Log("诊断:", diag)
		for _, m := range cl.take() {
			if bt, ok := m.(*proto.BattleTurn); ok {
				for _, x := range bt.Events {
					t.Logf("turn%d actor=%d kind=%s joint=%d", bt.Turn, x.Actor, x.Kind, x.Joint)
					if x.Joint >= 2 {
						nJoint++
					}
				}
			}
		}
	}
	if nJoint == 0 {
		t.Fatal("20 回合都没出合击")
	}
	t.Logf("出了 %d 条合击事件", nJoint)
}
