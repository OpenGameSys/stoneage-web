package world

import (
	"strings"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// 战斗中用第二套咒术（装备位 +100）施恩惠：应正常补血，不再走 target-30 的老路。
func TestMagicSecondSlotRecovery(t *testing.T) {
	w, db, g := setup(t)
	// 福利lv5弓：第一套滋润Lv5（ID14），第二套恩惠Lv5（ID24）
	var def *data.ItemDef
	for _, d := range g.Items {
		if d.MagicID == 14 && d.MagicID2 == 24 {
			def = d
			break
		}
	}
	if def == nil {
		t.Skip("没有带第二套恩惠的道具")
	}
	m2 := g.Battle.Magics[24]
	if m2 == nil || m2.Func != "MAGIC_Recovery" {
		t.Fatalf("ID24 应是 MAGIC_Recovery：%+v", m2)
	}
	c, cl := petOwner(t, w, db, "grace", 30, 60)
	id := int(c.ID)
	es := equipMagicItem(w, id, def)
	ene := petEnemy(t, g, 1)
	w.Do(func() {
		w.players[id].char.MP = 100
		target := enemyFighter(w, ene, 1, battle.EnemySlot(0))
		_ = target
		w.startBattleWith(w.players[id], []*battle.Fighter{enemyFighter(w, ene, 1, battle.EnemySlot(0))}, nil, nil)
		w.players[id].fight.b.F[10].Tactics = "gu:1"
	})
	cl.take()
	w.BattleCommand(id, "magic", 0, es+100) // 第二套恩惠，目标自己（0）
	tu, ok := find[*proto.BattleTurn](cl.take())
	if !ok {
		t.Fatal("应结算")
	}
	cast := false
	for _, ev := range tu.Events {
		if ev.Kind == "magic" && ev.Actor == 0 {
			cast = true
			if ev.Skill != m2.Name {
				t.Errorf("应放第二套 %s，实际 %+v", m2.Name, ev)
			}
			if !strings.Contains(ev.Skill, "恩惠") {
				t.Errorf("应放恩惠，实际 %s", ev.Skill)
			}
		}
	}
	if !cast {
		t.Fatalf("应有施法事件：%+v", tu.Events)
	}
}
