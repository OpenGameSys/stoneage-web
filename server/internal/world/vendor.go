package world

// 摆摊（_STREET_VENDOR：callfromcli.c lssproto_STREET_VENDOR_recv、char.c CHAR_sendStreetVendor / CHAR_sendStreetVendorDataToCli；
// 客户端 field.cpp 的摆摊钮与 StreetVendorWndfunc / StreetVendorBuyWndfunc）。H5 改：只做积分摊位（原版石币摊位不用）。
//
//	摆摊钮（Vendor cmd open）
//	  面前没有人：自己没摆 → 打开设定窗口（VendorSetup）；已经摆着 → 收起来改内容（有人在看就通知他"店家取消交易"）。
//	              自己站的格子上已经有别人在摆 → "你所站的位置已经有人在摆摊了"。
//	  面前有人：对方摆着 → 看他的摊位（VendorList，双方都是"交易中"，头上有记号）；东西卖完了说"店家东西卖完了"；
//	            对方没摆 / 正在和别人交易 → 和"面前没有人"一样处理自己的摊位。
//	设定（set）  最多 20 项（MAX_SELL_ITEM），每项是道具栏的一格或一只宠物加价钱（0..1000 万）；登出消失的道具、家族守护兽、
//	            骑着的宠物、送信中的宠物不能卖（那一项取消）；标题最多 16 个字节，空的是"欢迎光临!!"，前面加"[积分]"。
//	            摆着时不能走动、不能组队 / 交易 / 战斗（Move 挡掉，和原版客户端 iOnStreetVendor 一样）。
//	收摊（close）、买方不买了（leave）、看一项的详细资料（detail）、买（buy：选好的几项一起结帐，
//	            积分不够 / 道具栏或宠物栏满了就停下，前面买到的算数；货款是积分：扣买家账号、加卖家账号（db.AddPoints，
//	            同账号的角色共用），税按 rules.vendorTax 的百分比（原版 0），至少 1 分）。
//	离线摆摊（H5 新增）：开张的角色下线时不收摊——摊位留在地图上（连线换成 nopClient），买家照常买；
//	            货款照走账号积分；摊主再上线就把摊位接回来，卖完 / 收摊时才真正撤掉摊位实体。
//	登出（有摊位保留）、被传送走、开打时摊位收起来、买方离开（vendorClear）。

import (
	"context"
	"fmt"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// pointCtx 是积分数据库调用的超时 context（与 mall.go 一致）。
func pointCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 3*time.Second)
}

// addPoints 是 db.AddPoints 的封装（带超时），摆摊的积分扣 / 退都用它。
func (w *World) addPoints(accountID int64, delta int) (int, error) {
	ctx, cancel := pointCtx()
	defer cancel()
	return w.db.AddPoints(ctx, accountID, delta)
}

const (
	vendorMax      = 20       // MAX_SELL_ITEM
	vendorPriceMax = 10000000 // CHAR_sendStreetVendor 的价钱上限
	vendorTitleMax = 16       // _STREET_VENDOR_CHECK：标题的 GBK 字节数
	vendorIDBase   = 4_000_000 // 摆摊实体的 id：原版 NPC 1_000_000、地上物 2_000_000、复制体 3_000_000，这里用 4_000_000 起
)

type vendorEntry struct {
	kind  int // 0 道具 1 宠物（SV_KIND）
	slot  int // 道具栏格位 / 宠物栏格位（SV_INDEX）
	price int
	sold  bool
	// 开张时那一格的内容（买的时候核对，免得店家换了东西还按原价卖）：道具的编号与个数、宠物
	itemID int
	pile   int
	pet    *Pet
}

// vendorStall 是一个摊位（CHAR_WORKSTREETVENDOR 1 / 2 与贩卖清单）。H5 改：摊位是钉在地上的独立实体
// （kind "vendor"、图号 0 不画本体，客户端按 ObjMark.Vendor 画招牌三件套）——摊主开张后可以走开，
// 摊照常营业；st.owner 指回摊主（道具、宠物、名字都在摊主身上），st.ent 是地上的摊位实体。
type vendorStall struct {
	title   string
	entries []vendorEntry
	who     *entity // 正在看摊位的买家（CHAR_WORKSTREETVENDOR_WHO）
	owner   *entity // 摊主（玩家实体；离线摆摊时它在 vendorOffline 里，不在线）
	ent     *entity // 地上的摊位实体（收摊时撤掉）
}

// Vendor 是 lssproto_STREET_VENDOR_recv：cmd 是 open / set / close / leave / detail / buy。
func (w *World) Vendor(charID int, cmd, title string, kinds, slots, prices []int) {
	w.Do(func() {
		e := w.players[charID]
		if e == nil || e.fight != nil || e.watch != nil {
			return
		}
		switch cmd {
		case "open":
			if e.party != nil {
				w.sysMsg(e, "组队状态下不能交易", colorYellow)
				return
			}
			w.vendorOpen(e)
		case "set":
			w.vendorSet(e, title, kinds, slots, prices)
		case "close":
			w.vendorEnd(e)
		case "leave":
			w.vendorLeave(e)
		case "detail":
			if len(slots) > 0 {
				w.vendorDetail(e, slots[0])
			}
		case "buy":
			w.vendorBuy(e, slots)
		}
	})
}

// vendorOpen 是 'O'：按摆摊钮。面前的人、地上的摊位实体都算店家（H5 改：摊主可以走开，摊在地上）。
func (w *World) vendorOpen(e *entity) {
	if e.trade != nil {
		return
	}
	fx, fy := e.x+MOVE[e.dir][0], e.y+MOVE[e.dir][1]
	var front []*entity
	for _, o := range w.floors[e.floor] {
		if o == e || o.kind != "player" && o.kind != "vendor" {
			continue
		}
		if o.x == fx && o.y == fy || o.kind == "vendor" && o.x == e.x && o.y == e.y { // 面前那一格，或脚下踩着的摊位实体（点招牌寻路会走到摊位格上）
			front = append(front, o)
		}
	}
	for _, o := range front {
		if s := w.stallOf(o); s != nil && e.stall == nil {
			if s.owner.party != nil || s.owner.trade != nil {
				continue
			}
			if s.who != nil && s.who != e {
				w.sysMsg(e, "店家正在和别人交易", colorYellow)
				return
			}
			if w.vendorSoldOut(s) {
				w.sysMsg(e, "店家东西卖完了", colorYellow)
				return
			}
			w.vendorLeave(e)
			e.buying, s.who = s.owner, e
			w.sysMsg(e, "此家店铺以积分方式交易!", colorRed)
			w.vendorSendList(e, s.owner)
			w.broadcastMark(e)
			w.broadcastMark(s.owner)
			return
		}
		break // 对方没摆（或自己摆着）：照自己的摊位处理
	}
	if e.stall == nil {
		for _, o := range w.floors[e.floor] {
			if o != e && o.kind == "vendor" && o.x == e.x && o.y == e.y {
				w.sysMsg(e, "你所站的位置已经有人在摆摊了", colorYellow)
				return
			}
		}
		w.vendorLeave(e)
		e.client.Send(&proto.VendorSetup{Entries: []proto.VendorEntry{}})
		return
	}
	// 已经摆着：收起来改内容（CHAR_WORKSTREETVENDOR 1 / 2 → -1）
	msg := &proto.VendorSetup{Entries: w.vendorEntries(e.stall)}
	w.vendorEnd(e)
	e.client.Send(msg)
}

// vendorSet 是 'S'：设定贩卖内容并开张。摊位实体钉在人站的格子上（人可以走开，摊不动）。
func (w *World) vendorSet(e *entity, title string, kinds, slots, prices []int) {
	if e.buying != nil || e.trade != nil || e.party != nil {
		return
	}
	w.vendorEnd(e)
	if gbkLen(title) > vendorTitleMax {
		w.sysMsg(e, "摊位标题过长！", colorYellow)
		return
	}
	if title == "" {
		title = "欢迎光临!!"
	}
	st := &vendorStall{title: "[积分]" + title, owner: e}
	for i := 0; i < len(kinds) && i < len(slots) && i < len(prices) && len(st.entries) < vendorMax; i++ {
		price := max(0, min(vendorPriceMax, prices[i]))
		v := vendorEntry{kind: kinds[i], slot: slots[i], price: price}
		switch v.kind {
		case 0:
			if v.slot < data.EquipSlots || v.slot >= data.ItemSlots || e.inv[v.slot] == nil {
				continue
			}
			def := w.game.Items[e.inv[v.slot].ID]
			if def == nil {
				continue
			}
			if def.VanishDrop {
				w.sysMsg(e, "丢在地上会消失的道具不可贩卖，该选项取消", colorYellow)
				continue
			}
			v.itemID, v.pile = e.inv[v.slot].ID, e.inv[v.slot].count()
		case 1:
			if v.slot < 0 || v.slot >= PetSlots || e.pets.Pets[v.slot] == nil {
				continue
			}
			p := e.pets.Pets[v.slot]
			switch {
			case p.Guard:
				w.sysMsg(e, "家族守护兽无法贩卖，该选项取消", colorYellow)
				continue
			case e.pets.Ride == v.slot:
				w.sysMsg(e, "骑乘中的宠物无法贩卖，该选项取消", colorYellow)
				continue
			case p.Away:
				w.sysMsg(e, "送信中的宠物无法贩卖，该选项取消", colorYellow)
				continue
			}
			v.pet = p
		default:
			continue
		}
		dup := false
		for _, x := range st.entries {
			if x.kind == v.kind && x.slot == v.slot {
				dup = true
			}
		}
		if !dup {
			st.entries = append(st.entries, v)
		}
	}
	if len(st.entries) == 0 {
		return
	}
	// 摊位实体：图号 0 不画本体，摊位名走 ObjMark.Vendor，客户端照它画招牌三件套。
	// 不挡路（不是 "player" / "npc"，tileFree 不算 char）；点它按摊位处理。
	ent := &entity{id: vendorIDBase + w.vendorSeq, kind: "vendor", name: e.name, sprite: 0,
		floor: e.floor, x: e.x, y: e.y, dir: e.dir, client: nopClient{}, visible: map[int]bool{}}
	w.vendorSeq++
	st.ent = ent
	ent.stall = st // 摊位实体也带 stall：mark() 按它画招牌名（info() 的 Vendor 字段）
	e.stall = st
	w.addToFloor(ent)
	w.announce(ent)
	e.clearAction()
	w.sysMsg(e, "开始摆摊。摊位就摆在这里，人可以走开；再按一次摆摊钮可以修改内容或收摊。", colorYellow)
	w.broadcastMark(ent) // 摊位名的记号走地上的摊位实体（附近的人按它画招牌）
	w.broadcastMark(e)
}

// stallOf 是 o 处的摊位：摊位实体直接带；玩家带的是自己摆着的那个。
func (w *World) stallOf(o *entity) *vendorStall {
	return o.stall
}

// vendorEnd 是 'E'：收摊；有人在看就通知他取消。
func (w *World) vendorEnd(e *entity) {
	st := e.stall
	if st == nil {
		return
	}
	if b := st.who; b != nil {
		st.who, b.buying = nil, nil
		b.client.Send(&proto.VendorClose{})
		w.sysMsg(b, "店家取消交易", colorYellow)
		w.broadcastMark(b)
	}
	if ent := st.ent; ent != nil {
		w.removeFromFloor(ent) // 地上的摊位实体撤掉
	}
	st.ent = nil
	e.stall = nil
	w.broadcastMark(e)
}

// vendorLeave 是 'N'：买方不买了（或离开）。s 可能是玩家（stall 在它身上）或摊位实体前的买家情形。
func (w *World) vendorLeave(e *entity) {
	s := e.buying
	if s == nil {
		return
	}
	e.buying = nil
	if st := s.stall; st != nil && st.who == e {
		st.who = nil
		w.broadcastMark(s)
	}
	e.client.Send(&proto.VendorClose{})
	w.broadcastMark(e)
}

// vendorClear：登出、被传送、开打时收摊、离开别人的摊位。
func (w *World) vendorClear(e *entity) {
	w.vendorEnd(e)
	w.vendorLeave(e)
}

// buyingClear 是 e 正在看别人的摊时放下（leave 的离线摆摊分支用：它自己的摊保留，别人的不看了）。
func (w *World) buyingClear(e *entity) {
	w.vendorLeave(e)
}

// vendorOfflineRemove 把离线摊位真正撤掉（卖完 / 收摊 / 传送时）：从地图移除并清记录。
func (w *World) vendorOfflineRemove(e *entity) {
	if _, ok := w.vendorOffline[e.id]; !ok {
		return
	}
	delete(w.vendorOffline, e.id)
	w.vendorEnd(e) // 有人在看就通知他取消（摊位实体一起撤）
	w.saveProgress(e) // 卖出的道具 / 宠物已经从实体上拿掉，存一次档
	w.log.Info("离线摊位撤掉", "char", e.name)
}

// vendorOfflineReclaim 是摊主上线时把离线摊位接回来：摊位内容与卖掉的部分照旧，连线换回本人，从离线表里删除。
// 上线解析了新的道具栏 / 宠物栏，摊位里记的道具编号与个数照旧核对（vendorBuy），宠物指针按格位重新指向新实体。
func (w *World) vendorOfflineReclaim(e *entity) {
	old, ok := w.vendorOffline[e.id]
	if !ok {
		return
	}
	delete(w.vendorOffline, e.id)
	e.stall = old.stall
	e.buying = old.buying
	w.buyingClear(e) // 接回来时如果摊主还挂在别人的摊位上，先放下
	if e.stall != nil {
		e.stall.owner = e // 离线期间摊主指针换成新实体
		for i := range e.stall.entries {
			if v := &e.stall.entries[i]; v.kind == 1 && v.pet != nil {
				v.pet = e.pets.Pets[v.slot] // 宠物换成新实体解析出来的同一只（找不到就是没了，买时核对会作废）
			}
		}
		if b := e.stall.who; b != nil {
			b.buying = e // 正在看摊的买家改接新的实体
		}
	}
	w.log.Info("离线摊位接回", "char", e.name)
}

func (w *World) vendorSoldOut(st *vendorStall) bool {
	for _, v := range st.entries {
		if !v.sold {
			return false
		}
	}
	return true
}

// vendorEntries 是 CHAR_sendStreetVendorDataToCli 的内容：还没卖掉的各项（道具带名字、个数、图；宠物带名字、等级、形象）。
func (w *World) vendorEntries(st *vendorStall) []proto.VendorEntry {
	s := st.owner
	out := []proto.VendorEntry{}
	for i, v := range st.entries {
		if v.sold {
			continue
		}
		x := proto.VendorEntry{Index: i, Kind: v.kind, Slot: v.slot, Price: v.price}
		if v.kind == 0 {
			it := s.inv[v.slot]
			if it == nil || w.game.Items[it.ID] == nil {
				continue
			}
			def := w.game.Items[it.ID]
			x.Name, x.Pile, x.Image = def.Name, it.count(), def.Image
			if it.Name != "" {
				x.Name = it.Name
			}
		} else {
			p := s.pets.Pets[v.slot]
			if p == nil {
				continue
			}
			x.Name, x.Level, x.Sprite = p.Name, p.Level, p.Sprite
			if p.FreeName != "" {
				x.Name = p.FreeName + "（" + p.Name + "）"
			}
		}
		out = append(out, x)
	}
	return out
}

func (w *World) vendorSendList(b, s *entity) {
	if s.stall == nil {
		return
	}
	b.client.Send(&proto.VendorList{Seller: s.name, Title: s.stall.title, Entries: w.vendorEntries(s.stall)})
}

// vendorDetail 是 'D'：买方要看某一项的详细资料（CHAR_sendStreetVendorOneDataToCli）。
func (w *World) vendorDetail(b *entity, index int) {
	s := b.buying
	if s == nil || s.stall == nil || index < 0 || index >= len(s.stall.entries) {
		return
	}
	v := s.stall.entries[index]
	msg := &proto.VendorDetail{Index: index, Kind: v.kind}
	if v.kind == 0 {
		it := s.inv[v.slot]
		if it == nil || w.game.Items[it.ID] == nil {
			return
		}
		msg.Item = invItem(v.slot, it, w.game.Items[it.ID])
	} else {
		if s.pets.Pets[v.slot] == nil {
			return
		}
		msg.Pet = w.petInfo(s, v.slot)
	}
	b.client.Send(msg)
}

// vendorBuy 是 'B'：买方选好的几项一起结帐。货款是账号积分（H5 改：不用石币）——扣买家账号、加卖家账号
// （同账号的角色共用积分；离线摊主也照加，AddPoints 直接走数据库）。积分不够 / 道具栏或宠物栏满了就停下，
// 前面买到的算数；税按 rules.vendorTax 的百分比，至少 1 分。
func (w *World) vendorBuy(b *entity, want []int) {
	s := b.buying
	if s == nil || s.stall == nil {
		return
	}
	tax := max(0, min(100, w.Rules.VendorTax))
	bought := 0
	for n, index := range want {
		if n >= vendorMax {
			break
		}
		if index < 0 || index >= len(s.stall.entries) || s.stall.entries[index].sold {
			continue
		}
		v := &s.stall.entries[index]
		if v.price <= 0 { // 议价物品不能卖
			continue
		}
		if _, err := w.addPoints(b.char.AccountID, -v.price); err != nil {
			w.sysMsg(b, "你账号的积分不够。", colorRed)
			w.sendPoints(b)
			break
		}
		var name string
		if v.kind == 0 {
			it := s.inv[v.slot]
			if it == nil || w.game.Items[it.ID] == nil || it.ID != v.itemID || it.count() != v.pile {
				v.sold = true                          // 那一格的东西和开张时不一样（照理不会：摆着时不能动道具），这项作废
				w.addPoints(b.char.AccountID, v.price) // 积分退回
				continue
			}
			if w.addItem(b.inv, it) < 0 {
				w.sysMsg(b, "道具栏满了。", colorRed)
				w.addPoints(b.char.AccountID, v.price) // 积分退回
				break
			}
			s.inv[v.slot] = nil
			name = w.game.Items[it.ID].Name
		} else {
			p := s.pets.Pets[v.slot]
			if p == nil || p != v.pet || s.pets.Ride == v.slot {
				v.sold = true
				w.addPoints(b.char.AccountID, v.price) // 积分退回
				continue
			}
			if b.pets.free() < 0 {
				w.sysMsg(b, "宠物栏满了。", colorRed)
				w.addPoints(b.char.AccountID, v.price) // 积分退回
				break
			}
			pets := w.tradeTakePets(&tradeSide{e: s, pets: []int{v.slot}})
			w.tradeGivePets(b, pets)
			name = p.Name
		}
		fee := 0
		if tax > 0 {
			fee = max(1, v.price*tax/100)
		}
		w.addPoints(s.char.AccountID, v.price-fee) // 货款进卖家账号（离线摊主也生效）
		v.sold = true
		bought++
		w.sendPoints(b)
		w.sysMsg(b, fmt.Sprintf("买下了%s，花费 %d 积分。", name, v.price), colorYellow)
		if s.client != nil { // 离线摊主没有连线，跳过（s.client 是 nopClient 时 Send 无害，讯息也不用发）
			if fee > 0 {
				w.sysMsg(s, fmt.Sprintf("%s买走了%s，得到 %d 积分（税 %d）。", b.name, name, v.price-fee, fee), colorYellow)
			} else {
				w.sysMsg(s, fmt.Sprintf("%s买走了%s，得到 %d 积分。", b.name, name, v.price), colorYellow)
			}
		}
	}
	if bought > 0 {
		for _, x := range [2]*entity{b, s} {
			w.itemsChanged(x)
			w.petsChanged(x)
			w.saveProgress(x)
		}
		w.sendPointsToAccount(s.char.AccountID) // 卖家账号在线的角色积分余额刷新（离线摊主没有连线，跳过）
		if w.players[s.id] == s {
			if w.vendorSoldOut(s.stall) {
				w.sysMsg(s, "东西都卖完了。", colorYellow)
			}
		} else if w.vendorSoldOut(s.stall) {
			// 离线摊主的东西卖完了：撤掉地上的摊位实体（vendorOfflineRemove 里再存一次档）
			w.vendorOfflineRemove(s)
			return
		}
	}
	w.vendorSendList(b, s)
}
