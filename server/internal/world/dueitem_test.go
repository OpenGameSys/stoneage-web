package world

import (
	"testing"
	"time"
)

// 限时道具（Item.Due）：到期的被 tickDueItems 收回并提示，没到期的不动；战斗中不收。
func TestDueItems(t *testing.T) {
	w, db, _ := setup(t)
	c, _ := petOwner(t, w, db, "due", 10, 60)
	id := int(c.ID)
	def := w.game.Items[24151]
	if def == nil {
		t.Skip("数据里没有 24151")
	}

	// 一把过期一小时、一把还有 30 天
	expired := w.newItem(def)
	expired.Due = w.now().Add(-time.Hour).Unix()
	fresh := w.newItem(def)
	if fresh.Due == 0 {
		t.Fatal("ExpDays>0 的道具产生时应有 Due")
	}
	w.Do(func() {
		e := w.players[id]
		e.inv[10], e.inv[11] = expired, fresh
		w.tickDueItems(e)
		if e.inv[10] != nil {
			t.Error("过期的限时道具应被收回")
		}
		if e.inv[11] == nil {
			t.Error("没到期的不应收回")
		}
		// 战斗中不收
		e.inv[12] = w.newItem(def)
		e.inv[12].Due = w.now().Add(-time.Hour).Unix()
		e.fight = &fight{}
		w.tickDueItems(e)
		if e.inv[12] == nil {
			t.Error("战斗中不应收回")
		}
		e.fight = nil
		w.tickDueItems(e)
		if e.inv[12] != nil {
			t.Error("战斗结束后下一拍应收回")
		}
	})
}
