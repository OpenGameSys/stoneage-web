package world

import (
	"testing"

	"sa/server/internal/data"
)

// 新手礼盒（ITEM_NewbieGiftBox）：打开给整套新手装备 + 回复药×5；道具栏空位不够时不用掉。
func TestNewbieGiftBox(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "boxer", 10, 60)
	id := int(c.ID)
	gift := g.Items[32813]
	if gift == nil {
		t.Fatal("itemset6.txt 没有 32813 新手礼盒")
	}
	// 空背包直接开
	slot := bagSlot(w, id, gift)
	w.ItemUse(id, slot, 0)
	w.Do(func() {
		e := w.players[id]
		if e.inv[slot] != nil && e.inv[slot].ID == 32813 {
			t.Error("礼盒应用掉")
		}
		for _, want := range []int{2997, 2994, 2998, 2999, 2995, 2996, 2993} {
			n := 0
			for _, it := range e.inv {
				if it != nil && it.ID == want {
					n++
				}
			}
			if n != 1 {
				t.Errorf("新手装备 %d 应有 1 件，得 %d", want, n)
			}
		}
		n := 0
		for _, it := range e.inv {
			if it != nil && it.ID == 20628 {
				n++
			}
		}
		if n != 5 {
			t.Errorf("新手回复药应有 5 瓶，得 %d", n)
		}
	})
	cl.take()

	// 再领一个礼盒：把背包填到只剩 10 格空位（需要 11 格），打开要被拒
	w.Do(func() {
		e := w.players[id]
		free := 0
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			if e.inv[i] == nil {
				free++
			}
		}
		for i := data.EquipSlots; i < data.ItemSlots && free > 10; i++ {
			if e.inv[i] == nil {
				e.inv[i] = w.newItem(g.Items[480])
				free--
			}
		}
		if w.addItem(e.inv, w.newItem(gift)) < 0 {
			t.Fatal("礼盒放不进去")
		}
	})
	slot = bagSlot(w, id, gift)
	w.ItemUse(id, slot, 0)
	w.Do(func() {
		e := w.players[id]
		if e.inv[slot] == nil || e.inv[slot].ID != 32813 {
			t.Error("空位不够时礼盒不应被用掉")
		}
	})
	cl.take()
}
