package world

import (
	"fmt"
	"testing"

	"sa/server/internal/data"
)

func TestZZBattleExpChain(t *testing.T) {
	w, db, g := setup(t)
	_ = g
	h := data.Hometowns[0]
	c := newChar(t, db, "zzexp", h.Floor, h.X, h.Y)
	cl := &fakeClient{}
	w.Enter(c, cl)
	e := w.players[int(c.ID)]
	if e == nil {
		t.Fatal("进不了世界")
	}
	w.Do(func() {
		def := w.game.Items[32774]
		if def == nil {
			t.Fatal("32774 不存在")
		}
		slot := w.addItem(e.inv, w.newItem(def))
		fmt.Printf("道具放进 slot %d\n", slot)
		w.useAddExp(e, slot, def, nil)
		fmt.Printf("吃丹后 addExp: %+v\n", e.addExp)
		base := 100
		fmt.Printf("scaleExp(%d)=%d → boost=%d\n", base, w.Rules.scaleExp(base), e.addExp.boost(w.Rules.scaleExp(base)))
		fmt.Printf("gainExp(300) → ups=%d level=%d exp=%d\n", func() int { return w.gainExp(e, 300) }(), e.char.Level, e.char.Exp)
	})
}
