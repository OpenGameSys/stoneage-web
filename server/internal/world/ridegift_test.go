package world

import (
	"testing"
)

// 新手骑宠礼包：打开后各送一只当前角色骑得了的老虎与雷龙（mountSprite 非 0），宠物栏空位够才用掉。
func TestNewbieRideGift(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "rider", 10, 60)
	id := int(c.ID)
	gift := g.Items[32778]
	if gift == nil {
		t.Fatal("itemset6.txt 没有 32778 新手骑宠礼包")
	}
	slot := bagSlot(w, id, gift)
	w.ItemUse(id, slot, 0) // ItemUse 自己走 Do；不能嵌在 w.Do 里（会自等死锁）
	w.Do(func() {
		e := w.players[id]
		if len(petsOf(e)) != 2 {
			t.Fatalf("应得到两只宠物，现在 %d 只", len(petsOf(e)))
		}
		ps := petsOf(e)
		if w.mountSprite(e, ps[0].Sprite) == 0 || w.mountSprite(e, ps[1].Sprite) == 0 {
			t.Errorf("送的宠物应都能骑：%d / %d", ps[0].Sprite, ps[1].Sprite)
		}
		if e.inv[slot] != nil {
			t.Error("礼包应用掉")
		}
	})
	cl.take()
}

func petsOf(e *entity) []*Pet {
	var out []*Pet
	for _, p := range e.pets.Pets {
		if p != nil {
			out = append(out, p)
		}
	}
	return out
}
