package world

import (
	"testing"
)

// 洗点石（ITEM_PointReset）：等级与转生不变，已分配的四项点数全部收回。
func TestPointReset(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "washer", 50, 60)
	id := int(c.ID)
	def := g.Items[32814]
	if def == nil {
		t.Fatal("itemset6.txt 没有 32814 洗点石")
	}
	w.Do(func() {
		e := w.players[id]
		e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 30, 50, 40, 30
		e.char.Points = 0
		e.char.Trans = 2
	})
	slot := bagSlot(w, id, def)
	w.ItemUse(id, slot, 0)
	w.Do(func() {
		e := w.players[id]
		if e.inv[slot] != nil {
			t.Error("洗点石应用掉")
		}
		if e.char.Level != 50 || e.char.Trans != 2 {
			t.Errorf("等级/转生不应变：level=%d trans=%d", e.char.Level, e.char.Trans)
		}
		if e.char.Points != 150 {
			t.Errorf("应收回 150 点，得 %d", e.char.Points)
		}
		if e.char.Vital != 0 || e.char.Str != 0 || e.char.Tgh != 0 || e.char.Dex != 0 {
			t.Error("四项应清零")
		}
	})
	cl.take()
}
