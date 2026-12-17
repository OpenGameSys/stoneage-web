package world

import (
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/store"
)

// /petres：设定宠物的魔法抗性（Mag.Res）。
// 注意断言不能放在 w.Do 里跑：t.Fatalf 在世界协程里会 Goexit 把协程杀了，下一个 w.Do 就死锁。
func TestPetRes(t *testing.T) {
	w, db, g := setup(t)
	w.GMs = map[string]bool{"boss": true}
	enter := func(name string) (store.Character, *gmClient) {
		c := newChar(t, db, name, 1000, 47, 82)
		cl := &gmClient{account: name}
		w.Enter(c, cl)
		return c, cl
	}
	gm, _ := enter("Boss")
	pl, _ := enter("player")
	slot := givePet(t, w, int(pl.ID), petByTemp(t, g, 2), 1)

	// 指定角色：/petres player 1 水 100 → 第 1 格的水抗性（Res[1]）
	w.GmCommand(int(gm.ID), "/petres player 1 水 100")
	var mag *battle.MagicSkill
	w.Do(func() { mag = w.players[int(pl.ID)].pets.Pets[slot].Mag })
	if mag == nil || mag.Res[1] != 100 {
		t.Fatalf("水抗性没设上：%+v", mag)
	}

	// 自己的宠：先给 GM 一只，/petres 1 地 80 → 地抗性（Res[0]）
	gslot := givePet(t, w, int(gm.ID), petByTemp(t, g, 2), 1)
	w.GmCommand(int(gm.ID), "/petres 1 地 80")
	w.Do(func() { mag = w.players[int(gm.ID)].pets.Pets[gslot].Mag })
	if mag == nil || mag.Res[0] != 80 {
		t.Fatalf("地抗性没设上：%+v", mag)
	}
}
