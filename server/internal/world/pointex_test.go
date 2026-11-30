package world

import (
	"context"
	"testing"

	"sa/server/internal/proto"
)

// mkPet 手工拼一只宠物（不经过捕获，直接设成长轨迹）。
// born 是捕获/转生时的体腕耐敏，now 是现在的：实际每级成长 = (now-born)/(Level-GetLevel)。
func mkPet(born, now [4]int, level, trans int) *Pet {
	pet := &Pet{Name: "测试宠", TempNo: 1, Level: level, GetLevel: 1, Trans: trans,
		Vital: now[0], Str: now[1], Tgh: now[2], Dex: now[3], HP: 100}
	pet.Born = &born
	return pet
}

// TestPointExPetOK 换积分的条件：一转、140 级、实际每级成长 ≥ 6.0（×100 = 600）。
// 140 级 = 139 级成长；born 总和 400、now 总和 X 时每级成长 = (X−400)/139：
// X=1274 → 6.29 达标，X=1233 → 5.99 差一点。
func TestPointExPetOK(t *testing.T) {
	w, _, _ := setup(t)
	cases := []struct {
		name string
		pet  *Pet
		ok   bool
	}{
		{"一转140级实际成长6.29（达标）", mkPet([4]int{100, 100, 100, 100}, [4]int{318, 318, 318, 318}, 140, 1), true},
		{"实际成长5.99（差一点）", mkPet([4]int{100, 100, 100, 100}, [4]int{308, 308, 308, 308}, 140, 1), false},
		{"没转生", mkPet([4]int{100, 100, 100, 100}, [4]int{318, 318, 318, 318}, 140, 0), false},
		{"二转", mkPet([4]int{100, 100, 100, 100}, [4]int{318, 318, 318, 318}, 140, 2), false},
		{"没到140级", mkPet([4]int{100, 100, 100, 100}, [4]int{318, 318, 318, 318}, 139, 1), false},
		{"转生后还没升过级", func() *Pet { p := mkPet([4]int{100, 100, 100, 100}, [4]int{100, 100, 100, 100}, 1, 1); p.Level = 140; return p }(), false},
		{"没有Born（旧存档）", func() *Pet { p := mkPet([4]int{100, 100, 100, 100}, [4]int{318, 318, 318, 318}, 140, 1); p.Born = nil; return p }(), false},
	}
	w.Do(func() {
		for _, c := range cases {
			if got := w.pointExPetOK(c.pet); got != c.ok {
				t.Errorf("%s：pointExPetOK = %v，要 %v", c.name, got, c.ok)
			}
		}
	})
}

// TestPointExConvert 走完选宠、二次确认的流程：确认后宠物回收、账号积分 +1；拒绝则宠物还在。
func TestPointExConvert(t *testing.T) {
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "兑换者", 60, 60)
	id := int(c.ID)
	npc := &entity{id: 9, kind: "npc"} // pointExReply 只用 n.id 发窗口
	good := mkPet([4]int{100, 100, 100, 100}, [4]int{318, 318, 318, 318}, 140, 1)
	bad := mkPet([4]int{100, 100, 100, 100}, [4]int{308, 308, 308, 308}, 140, 1)

	// 合格的宠物：选宠 → 二次确认窗口 → 确认 → 宠物没了、积分 1
	w.Do(func() {
		e := w.players[id]
		e.pets.Pets[0], e.pets.Pets[1] = good, bad
		w.pointExReply(e, npc, &npcWindow{npc: npc.id, seq: pxPetSel}, 0, "1")
	})
	if win, ok := find[*proto.NpcWindow](cl.take()); !ok || win.Seq != pxPetAsk {
		t.Fatalf("合格宠物选完应弹二次确认窗口（seq %d）：%v", pxPetAsk, win)
	}
	var name string
	w.Do(func() {
		e := w.players[id]
		name = e.pets.Pets[0].displayName()
		win := e.window
		w.pointExReply(e, npc, win, BtnYes, "")
	})
	msgs := cl.take()
	if _, ok := find[*proto.PointInfo](msgs); !ok {
		t.Error("兑换后应给客户端推 PointInfo")
	}
	w.Do(func() {
		if w.players[id].pets.Pets[0] != nil {
			t.Error("确认后宠物应被回收")
		}
		if w.players[id].pets.Pets[1] == nil {
			t.Error("另一只宠物不应被回收")
		}
	})
	if n, _ := db.GetPoints(context.Background(), c.AccountID); n != 1 {
		t.Fatalf("兑换后账号积分应 1，实际 %d", n)
	}
	_ = name

	// 不合格的宠物：选了会提示不符合条件，宠物还在
	w.Do(func() {
		e := w.players[id]
		w.pointExReply(e, npc, &npcWindow{npc: npc.id, seq: pxPetSel}, 0, "2")
	})
	msgs = cl.take()
	if win, ok := find[*proto.NpcWindow](msgs); !ok || win.Seq != pxItemTodo {
		t.Fatalf("不合格宠物应提示不符合条件（seq %d）", pxItemTodo)
	}
	w.Do(func() {
		if e := w.players[id]; e.pets.Pets[1] == nil {
			t.Error("不合格的宠物不应被回收")
		}
	})
	if n, _ := db.GetPoints(context.Background(), c.AccountID); n != 1 {
		t.Fatalf("不合格宠物不应加分，积分应仍 1，实际 %d", n)
	}

	// 二次确认点了拒绝：宠物还在、积分不变
	w.Do(func() {
		e := w.players[id]
		e.window = &npcWindow{npc: npc.id, seq: pxPetAsk, kind: "message", buttons: BtnYesNo, pet: 1}
		w.pointExReply(e, npc, e.window, BtnNo, "")
	})
	cl.take()
	w.Do(func() {
		if e := w.players[id]; e.pets.Pets[1] == nil {
			t.Error("拒绝后宠物应还在")
		}
	})
	if n, _ := db.GetPoints(context.Background(), c.AccountID); n != 1 {
		t.Fatalf("拒绝后积分应仍 1，实际 %d", n)
	}
}

// TestPointExNoPet 没有任何可换宠物时不弹选宠框，直接谈话框说明（有空宠物栏与没宠物两种文案）。
func TestPointExNoPet(t *testing.T) {
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "没宠者", 60, 60)
	id := int(c.ID)
	npc := &entity{id: 9, kind: "npc"}

	// 有宠物但全部不合格：说明带了几天宠物、没有一只符合
	w.Do(func() {
		e := w.players[id]
		e.pets.Pets[0] = mkPet([4]int{100, 100, 100, 100}, [4]int{308, 308, 308, 308}, 140, 1) // 一转140级但成长不够
		w.pointExPetSelect(e, npc)
	})
	if win, ok := find[*proto.NpcWindow](cl.take()); !ok || win.Kind == "petselect" {
		t.Fatalf("没有可换宠物时应发说明窗口而不是选宠框：%+v", win)
	} else if win.Kind != "message" {
		t.Fatalf("应发 message 说明窗口，实际 %s", win.Kind)
	}

	// 宠物栏全空：说明没有宠物
	w.Do(func() {
		e := w.players[id]
		e.pets.Pets[0] = nil
		w.pointExPetSelect(e, npc)
	})
	if win, ok := find[*proto.NpcWindow](cl.take()); !ok || win.Kind != "message" {
		t.Fatalf("宠物栏全空应发说明窗口：%+v", win)
	}
}
