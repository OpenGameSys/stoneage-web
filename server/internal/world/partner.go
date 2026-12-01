package world

import (
	"fmt"

	"sa/server/internal/battle"
)

// 强力伴侣（额外新功能）：玩家可以召唤一个自己的复制体加入队伍——人物复制（原角色 70% 的能力值）与
// 出战宠物的复制（也是 70%）。复制体没有连线，战斗里自动普通攻击（resolveTurn 注入指令），不用玩家管。
// 再点一次按钮（或本体下线 / 队伍解散）就把它收回去。
//
// 复制体的安全设计：
//   - kind 照 "player" 画（队伍窗口显示真实数值、名字颜色正常），但 client 为 nil，所以所有 client.Send 都不会发生
//     （各处已经按 m.client != nil / o.client != nil 过滤；直接对它 Send 的地方走 nopClient——这里干脆给 nil client，
//     发送前都判了 nil）。
//   - char.ID 为 0：saveProgress 的 UPDATE ... WHERE id = 0 影响 0 行，没有副作用。
//   - inv 为 nil：stats() 与 battleCrush 已经按 e.inv == nil 处理。
//   - 没有队伍跟随之外的世界行为：不进 players 表、不存档、不进家族、任务刷新按 client == nil 跳过。

// partnerIDBase 编复制体的 id：原版 NPC 是 1_000_000 起、地上物 2_000_000 起，这里用 3_000_000 起免得撞上。
const partnerIDBase = 3_000_000

// partnerRate 是复制体各数值的百分比。
const partnerRate = 70

// ClonePartner 收到客户端的召唤 / 收回请求：本体已有复制体就全部收回，没有就一次召唤到队伍满员——
// 没有队伍就本体当队长，加上 4 个复制体；已经在别的队伍里就补满空位到 5 人。
func (w *World) ClonePartner(charID int) {
	w.Do(func() {
		e := w.players[charID]
		if e == nil {
			return
		}
		mine := w.myClones(e)
		if len(mine) > 0 { // 开关：再点一次全部收回（队友召唤的归队友管）
			for _, s := range mine {
				w.removePartner(s, e, "")
			}
			w.sysMsg(e, "强力伴侣已收回。", colorYellow)
			// 召唤时没有队伍是临时建的队（本体当队长）；全部收回后队里只剩本体就解散，回到没有队伍的状态
			// （本来就和别人组队的，还有真人队友在，队伍照常保留）
			if p := e.party; p != nil && p.leader() == e {
				solo := true
				for _, m := range p.slots[1:] {
					if m != nil {
						solo = false
						break
					}
				}
				if solo {
					w.leaveParty(e, false)
				}
			}
			return
		}
		if e.fight != nil {
			w.sysMsg(e, "战斗中无法召唤强力伴侣。", colorYellow)
			return
		}
		if e.pets.Battle < 0 || e.pets.Pets[e.pets.Battle] == nil || e.pets.Pets[e.pets.Battle].HP <= 0 {
			w.sysMsg(e, "没有出战的宠物，无法召唤强力伴侣。", colorYellow)
			return
		}
		w.createPartner(e) // 没有队伍时顺便建队（本体当队长）
		n := 1
		for e.party.free() >= 0 { // 一直召唤到没有空位
			w.createPartner(e)
			n++
		}
		w.sysMsg(e, fmt.Sprintf("强力伴侣×%d 加入了队伍！", n), colorYellow)
	})
}

// myClones 是 e 召唤的全部复制体。
func (w *World) myClones(e *entity) []*entity {
	var out []*entity
	for _, s := range w.partyClones(e) {
		if s.partner == e {
			out = append(out, s)
		}
	}
	return out
}

// partyClones 是 e 所在队伍里的复制体（复制体要么跟着本体入队，要么不出现）。
func (w *World) partyClones(e *entity) []*entity {
	if e.party == nil {
		return nil
	}
	var out []*entity
	for _, m := range e.party.slots {
		if isClone(m) {
			out = append(out, m)
		}
	}
	return out
}

// isClone 判断 e 是不是复制体。
func isClone(e *entity) bool { return e != nil && e.partner != nil }

// createPartner 造出复制体（人物 + 宠物，各 70%），放到玩家旁边的空格并加入队伍（没有队伍就自己当队长）。
func (w *World) createPartner(src *entity) {
	// 人物复制：能力值照原角色的 70%。char.ID 设 0：saveProgress 的 UPDATE 影响 0 行，没有副作用。
	c := src.char
	scale := func(v int) int { return v * partnerRate / 100 }
	c.ID = 0
	c.HP, c.MP = max(1, scale(c.HP)), scale(c.MP)
	c.Vital, c.Str, c.Tgh, c.Dex = scale(c.Vital), scale(c.Str), scale(c.Tgh), scale(c.Dex)
	// 装备照本体深拷贝一份（武器 / 防具的数值都生效）：stats() 与 playerFighter 里的 w.weapon(e.inv)
	// 按装备算攻击范围，复制体就与本体用一样的武器攻击。装备的耐久磨损（battleCrush → wearItem）只动这份拷贝。
	c.Items = src.char.Items

	// 宠物复制：出战宠物照 70%（宠物身上的道具也深拷贝，petDerive 照算）
	sp := src.pets.Pets[src.pets.Battle]
	p := *sp
	p.HP = max(1, scale(p.HP))
	p.Vital, p.Str, p.Tgh, p.Dex = scale(p.Vital), scale(p.Str), scale(p.Tgh), scale(p.Dex)
	p.FreeName = ""
	p.Name = sp.displayName() + "的复制"
	if sp.Items != nil {
		p.Items = make([]*Item, len(sp.Items))
		for i, it := range sp.Items {
			if it != nil {
				x := *it
				p.Items[i] = &x
			}
		}
	}
	p.Away = false

	pb := &petBag{Battle: 0, Ride: -1, Standby: -1}
	pb.Pets[0] = &p

	// 形象照本体现在的样子（骑乘、变身、武器都已在 src.sprite 里定格）
	w.partnerSeq++ // 递增：满队一次召 4 个，ID 撞了 addToFloor 会互相覆盖（地图上只剩最后一个）
	clone := &entity{
		id:      partnerIDBase + w.partnerSeq,
		kind:    "player",
		name:    src.name + "的复制",
		sprite:  src.sprite,
		floor:   src.floor,
		x:       src.x,
		y:       src.y,
		char:    c,
		pets:    pb,
		inv:     parseInventory(c.Items), // 照本体的装备深拷一份（Item 逐个复制）；battleCrush / statusOf / weapon 都切 e.inv[:]
		partner: src,
		visible: map[int]bool{},
		client:  nopClient{},
	}
	// 找玩家旁边一个可走的空格；找不到就重叠在玩家身上（原版召唤物允许重叠）
	for d := range MOVE {
		nx, ny := src.x+MOVE[d][0], src.y+MOVE[d][1]
		if w.tileFree(src.floor, nx, ny, "char") {
			clone.x, clone.y = nx, ny
			break
		}
	}
	w.addToFloor(clone)
	w.announce(clone)

	// 入队：本体没有队伍就当队长；复制体从第一个空位排进去（ClonePartner 会一直叫到满员）
	if src.party == nil {
		p := &party{}
		p.slots[0] = src
		src.party = p
		w.broadcastMark(src)
	}
	slot := src.party.free()
	if slot < 0 { // 队伍满了不召唤
		w.sysMsg(src, "队伍已满，无法召唤强力伴侣。", colorYellow)
		w.removeFromFloor(clone)
		return
	}
	pt := src.party
	pt.slots[slot] = clone
	clone.party = pt
	w.broadcastMark(clone)
	for _, m := range pt.slots { // 队伍窗口刷新：每个有画面的人拿到全部格子的资料（与 joinPartyMain 一致）
		if m == nil || m.client == nil || isClone(m) {
			continue
		}
		for i, x := range pt.slots {
			if x != nil {
				m.client.Send(w.partyMember(pt, i))
			}
		}
	}
}

// removePartner 把复制体从队伍与地图上拿掉。src 是本体（可能已下线，nil 时只清地图）。
func (w *World) removePartner(clone, src *entity, msg string) {
	if clone.fight != nil { // 战斗中把它当作离场（Escaped），其余人继续
		ft := clone.fight
		ft.b.F[ft.slot].Escaped = true
		if pf := ft.b.F[ft.slot+5]; pf != nil {
			pf.Escaped = true
		}
		room := ft.room
		room.removeMember(clone)
		clone.fight = nil
		if len(room.members) == 0 {
			if room.timer != nil {
				room.timer.Stop()
			}
			w.endWatchers(room)
		} else if room.ending { // endBattle 结算中：房间正在收尾，不能再触发回合结算（endMember 清掉的 fight 会撞 nil）
			// 只把它从结算名单上拿掉，剩下的照常
		} else {
			w.tryResolve(room)
		}
	}
	if clone.party != nil {
		p := clone.party
		slot := -1
		for i, m := range p.slots {
			if m == clone {
				p.slots[i], slot = nil, i
			}
		}
		clone.party = nil
		if slot >= 0 { // 复制体那一格的清空状态广播给所有有画面的人（本体也收，提示不重复发）
			empty := w.partyMember(p, slot)
			for _, m := range p.slots {
				if m == nil || m.client == nil {
					continue
				}
				m.client.Send(empty)
				if msg != "" && m != src {
					w.sysMsg(m, msg, colorYellow)
				}
			}
		}
	}
	w.removeFromFloor(clone)
	if src != nil && src.client != nil && msg != "" {
		w.sysMsg(src, msg, colorYellow)
	}
}

// cleanupClones 是本体下线（world.leave 之前）或队长解散队伍时调用的：把它队伍里的复制体全部收回。
func (w *World) cleanupClones(e *entity) {
	for _, s := range w.partyClones(e) {
		w.removePartner(s, nil, "")
	}
}

// resolveClones 是 resolveTurn 开头调用的：给每个复制体注入这回合的指令（本体与宠物都普通攻击，
// 目标照自己的本体这回合选的目标——大家指同一个目标才有合击；本体没下指令 / 目标无效时 -1 随机），
// 这样 tryResolve 不会因为复制体没有指令而卡住。
func (w *World) resolveClones(room *battleRoom) {
	for _, m := range room.members {
		if !isClone(m) || m.fight == nil { // 结算中途 fight 可能已被清掉（endMember）
			continue
		}
		ft := m.fight
		target := -1
		for _, o := range room.members { // 本体就是 m.partner 指向的那个实体（本体自己的 partner 是 nil，不能拿 o.partner 比较）
			if o == m.partner && o.fight != nil && o.fight.cmd != nil {
				t := o.fight.cmd.Target
				// 只抄敌方槽位（复制体是普通攻击，目标是己方槽位的指令——给自己补道具、
				// 换宠、魔法指队友等——不能照抄，否则复制体会转身打自己人）
				if t >= 10 && t < battle.Slots && ft.b.F[t].Side() != ft.b.F[ft.slot].Side() {
					target = t
				}
				break
			}
		}
		if ft.cmd == nil && ft.b.F[ft.slot].Alive() {
			ft.cmd = &battle.Command{Kind: battle.Attack, Target: target}
		}
		if ft.petCmd == nil && ft.pet >= 0 && ft.b.F[ft.slot+5] != nil && ft.b.F[ft.slot+5].Alive() {
			ft.petCmd = &battle.Command{Kind: battle.Attack, Target: target}
		}
	}
}
