package world

import (
	"strings"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// 装备不再受损（2026-12-17 私服调整）：battleCrush / battleTooth 都停用，耐久不动；
// setDur（耐久到 0 消失）只对修复类流程有意义，照旧能用。
func TestItemCrush(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "worn", 10, 60)
	id := int(c.ID)
	var helm *data.ItemDef
	for _, d := range g.Items {
		if data.EquipSlot(d.Type) == data.SlotHead && d.Durability > 0 && d.Level <= 1 && (helm == nil || d.ID < helm.ID) {
			helm = d
		}
	}
	if helm == nil {
		t.Skip("没有头盔")
	}
	var ft *fight
	w.Do(func() {
		e := w.players[id]
		e.inv[data.SlotHead] = w.newItem(helm)
		en := enemyFighter(w, petEnemy(t, g, 1), 1, battle.EnemySlot(0))
		w.startBattleWith(e, []*battle.Fighter{en}, nil, nil)
		ft = e.fight
		before := itemDur(helm, e.inv[data.SlotHead])
		w.battleCrush(e, ft, en, ft.b.F[ft.slot], 10)
		if got := itemDur(helm, e.inv[data.SlotHead]); got != before {
			t.Errorf("装备不应磨损：%d → %d", before, got)
		}
		if s := itemDamage(helm, e.inv[data.SlotHead]); !strings.HasSuffix(s, "%") {
			t.Errorf("耐久度应显示百分比：%s", s)
		}
		w.battleTooth(e, ft)
		if it := e.inv[data.SlotHead]; it == nil || it.Crush != 0 || it.Dur != helm.Durability {
			t.Errorf("啮齿术不应咬坏装备：%+v", it)
		}
		w.setDur(e, ft, e.inv[:], data.SlotHead, helm, 0, false)
		if e.inv[data.SlotHead] != nil {
			t.Error("耐久到 0 应消失")
		}
	})
	if !strings.Contains(fmtMsgs(cl.take()), "因过度损坏而消失") {
		t.Error("应说因过度损坏而消失")
	}
}
