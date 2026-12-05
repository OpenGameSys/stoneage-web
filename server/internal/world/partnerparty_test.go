package world

import "testing"

// 强力伴侣全部收回后，召唤时临时建的队要解散（本体回到没有队伍的状态）；
// 本来就和真人组队的，收回后队伍照常保留。
func TestClonePartnerRecallDisband(t *testing.T) {
	w, db, g := setup(t)
	c, _ := petOwner(t, w, db, "peakpeak", 60, 100)
	id := int(c.ID)
	ene := petEnemy(t, g, 1)
	givePet(t, w, id, ene, 60)
	w.Do(func() { w.players[id].pets.Battle = 0 })

	// 没队伍时召唤：临时建队（队长 + 4 复制体）
	w.ClonePartner(id)
	w.Do(func() {
		e := w.players[id]
		if e.party == nil {
			t.Fatal("召唤后应有队伍")
		}
		if e.party.leader() != e {
			t.Fatal("本体应是队长")
		}
		if len(w.myClones(e)) == 0 {
			t.Fatal("应有复制体")
		}
	})
	// 再点一次：全部收回
	w.ClonePartner(id)
	w.Do(func() {
		e := w.players[id]
		if len(w.myClones(e)) != 0 {
			t.Fatal("复制体应全部收回")
		}
		if e.party != nil {
			t.Fatal("全部收回后队伍应解散（召唤时临时建的队）")
		}
	})
}

// 真人队友的场景：两人组队，其中一人召唤再收回，队伍要保留。
func TestClonePartnerRecallKeepParty(t *testing.T) {
	w, db, _ := setup(t)
	c1, cl1 := petOwner(t, w, db, "leader", 60, 100)
	c2, _ := petOwner(t, w, db, "mate", 60, 100)
	id1, id2 := int(c1.ID), int(c2.ID)
	ene := petEnemy(t, w.game, 1)
	givePet(t, w, id1, ene, 60)
	w.Do(func() { w.players[id1].pets.Battle = 0 })

	// 两人面对面站好（petOwner 都在 (47,82)：把 mate 挪到旁边一格），mate 面向 leader 发组队
	// （PartyRequest 内部也走 w.Do，不能在 w.Do 里再调它，直接调 joinParty）
	w.Do(func() {
		w.players[id2].x, w.players[id2].y = 48, 82
		w.players[id2].dir = 1 // MOVE[1] = {-1, 0}：面向 (47,82) 的 leader
		w.joinParty(w.players[id2])
	})
	w.Do(func() {
		if w.players[id1].party == nil {
			t.Fatal("组队失败")
		}
		if w.players[id1].party.slots[1] != w.players[id2] {
			t.Fatal("mate 应在队伍里")
		}
	})
	// leader 召唤（队伍只有 2 人，补满到 5：3 个复制体）再收回
	w.ClonePartner(id1)
	w.Do(func() {
		if len(w.myClones(w.players[id1])) == 0 {
			t.Fatal("应有复制体")
		}
	})
	w.ClonePartner(id1)
	w.Do(func() {
		e := w.players[id1]
		if len(w.myClones(e)) != 0 {
			t.Fatal("复制体应全部收回")
		}
		if e.party == nil {
			t.Fatal("还有真人队友，队伍应保留")
		}
		if e.party.slots[1] != w.players[id2] {
			t.Fatal("队友应在队伍里")
		}
	})
	if len(cl1.take()) < 0 {
		t.Fatal("unused")
	}
}
