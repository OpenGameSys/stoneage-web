// 商城（额外新功能，原版没有）：右下角商城按钮打开的多 tab 窗口，点"购买"送 MallBuy。
// 服务端照白名单发货（客户端只送道具号，价格在服务端定，防止改包 0 元购任意道具）。
// 石币商城扣石币（存在角色上）；积分商城扣账号积分（同账号的角色共用，扣成负数拒绝）。
package world

import (
	"context"
	"errors"
	"fmt"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// mallGoods 是商城的商品清单：道具号 → 商城商品（价格与货币）。石币商城与积分商城共用这一个白名单，
// 客户端两页的商品都从这里出（client/src/mallwnd.ts 的 COIN_GOODS / POINT_GOODS）。
// Pet 非 0 时买的不是道具而是宠物（敌人编号），79 级满属性（mallPet 一节），一次一只。
var mallGoods = map[int]mallItem{
	12808: {Price: 0, Coin: true},                                   // 豪华船生鱼片（itemset6 ID=12808，原价 10）：石币 0
	24151: {Price: 10, Coin: false},                                 // 福利lv5弓（30 天有效期，ExpDays=30）：积分 10
	32810: {Price: 10, Coin: false},                                 // 年兽礼盒（随机一只年兽）：积分 10
	2240:  {Price: 50, Coin: false},                                 // 宠技罐头（习得撕裂伤口1，Argument=615）：积分 50
	2547:  {Price: 5, Coin: false, Pet: 2547, Name: "79级玛蕾菲雅（满成长）"}, // 宠物转生用：积分 5
	// 高成长宠物系列（H5 扩展，2026-12-16）：79 级满属性发货（mallPet），成长标签是本体体感档位
	33024: {Price: 1, Coin: false, Pet: 33024, Lv: 1, Name: "零氪核凸怪（5.5成长）"},
	3104:  {Price: 12, Coin: false, Pet: 3104, Lv: 1, Name: "6.0成长 水10 邦司凉朵"},
	3102:  {Price: 12, Coin: false, Pet: 3102, Lv: 1, Name: "5.8成长 火1风9 斑尼迪克"},
	33224: {Price: 10, Coin: false}, // 斑尼迪克骑乘证明（RIDE_PET13，双击学骑斑尼迪克）：积分 10
	2546:  {Price: 18, Coin: false, Pet: 2546, Lv: 1, Name: "6.2成长 火5风5 六转机械人龙"},
	18049: {Price: 25, Coin: false, Pet: 18049, Lv: 1, Name: "6.4成长 风10 风暴"},
	20025: {Price: 35, Coin: false, Pet: 20025, Lv: 1, Name: "6.5成长 地5水5 Rebirth艾迪希洛"},
	1610:  {Price: 50, Coin: false, Pet: 1610, Lv: 1, Name: "6.8成长 水10 佩鲁夏"},
	// PK 系列道具（名字 PK 开头的全部）：石币 0
	2172: {Price: 0, Coin: true}, // PK用气力回复药（气 100）
	2173: {Price: 0, Coin: true}, // PK用耐久力回复药（耐 800）
	2174: {Price: 0, Coin: true}, // PK用豪华船生鱼片（我方全体耐 500，料理）
	2175: {Price: 0, Coin: true}, // PK用麻辣什锦火锅（全体沉默回复）
	2176: {Price: 0, Coin: true}, // PK用威鲁护身符1（魅+1 守护精灵，装备）
	2177: {Price: 0, Coin: true}, // PK用阿西美拉护身符1（魅+1 光精灵，装备）
	2178: {Price: 0, Coin: true}, // PK用美丽尼亚护身符1（魅+1 镜精灵，装备）
	2179: {Price: 0, Coin: true}, // PK用缪雷金币（魅+5 奥萝拉精灵，装备）
	2180: {Price: 0, Coin: true}, // PK用阿鲁帖拉金币（魅+5 彩虹精灵，装备）
	2181: {Price: 0, Coin: true}, // PK用阿萨Lv5金币（魅+5 大地精灵Lv5，装备）
	2182: {Price: 0, Coin: true}, // PK用阿昆尼斯Lv5金币（魅+5 水精灵Lv5，装备）
	2183: {Price: 0, Coin: true}, // PK用芙雷美雅Lv5金币（魅+5 火精灵Lv5，装备）
	2184: {Price: 0, Coin: true}, // PK用温蒂妮Lv5的金币（魅+5 风精灵Lv5，装备）
	2185: {Price: 0, Coin: true}, // PK用西鲁菲雅Lv2护身符（魅+1 高等净化精灵Lv2，装备）
}

type mallItem struct {
	Price int    // 价格（石币或积分）
	Coin  bool   // true 石币、false 积分
	Pet   int    // 非 0：买的是这个敌人编号的宠物，不发道具
	Lv    int    // 发货等级：0 是 79（玛蕾菲雅转生用），高成长宠系列是 1（玩家自己养）
	Name  string // 商城的商品名（宠物没有 itemset6 的名字，提示与文案用）
}

// MallBuy 处理商城购买：item/count 都在白名单与合理范围内才发货，钱不够拒绝。
func (w *World) MallBuy(charID int, item, count int) {
	w.Do(func() {
		e := w.players[charID]
		if e == nil {
			return
		}
		w.log.Info("商城购买请求", "char", e.char.Name, "item", item, "count", count)
		g, ok := mallGoods[item]
		if !ok {
			w.sysMsg(e, "这件道具不在商城清单里。", colorYellow)
			return // 不在商城清单里（面板上没有的道具）不发货
		}
		if count < 1 || count > 10 {
			return
		}
		if e.fight != nil {
			w.sysMsg(e, "战斗中不能购买。", colorYellow)
			return
		}
		if g.Pet != 0 { // 买宠物：一次一只，宠物栏要有空位
			w.mallBuyPet(e, g)
			return
		}
		def := w.game.Items[item]
		if def == nil {
			return
		}
		total := g.Price * count
		pointsNow := 0 // 积分购买时扣完的余额（给最后的提示用）
		free := 0
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			if e.inv[i] == nil {
				free++
			}
		}
		if free == 0 {
			w.sysMsg(e, "道具栏满了，先腾出空位再买。", colorYellow)
			if !g.Coin { // 积分已扣，退回去
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				w.db.AddPoints(ctx, e.char.AccountID, total)
				cancel()
			}
			return
		}
		if count > free {
			count = free // 同 shopBuy：按空格数买
		}
		bought := 0
		for range count {
			if w.addItem(e.inv, w.newItem(def)) < 0 {
				break
			}
			bought++
			w.sysMsg(e, "获得"+def.Name, colorYellow)
		}
		if !g.Coin && bought < count { // 积分按实际买到的退差价（addItem 理论上不会再失败，保险）
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			if n, err := w.db.AddPoints(ctx, e.char.AccountID, g.Price*(count-bought)); err == nil {
				pointsNow = n
			}
			cancel()
		}
		if g.Coin {
			e.char.Gold -= total
		}
		if bought < count {
			w.sysMsg(e, fmt.Sprintf("道具栏空位不够，只买到了 %d 个。", bought), colorYellow)
		}
		if !g.Coin { // 积分购买：提示扣了多少、还剩多少（余额同时经 PointInfo 推给客户端）
			w.sysMsg(e, fmt.Sprintf("花费 %d 积分购买「%s」× %d，剩余 %d 积分。", g.Price*bought, def.Name, bought, pointsNow), colorYellow)
		}
		w.itemsChanged(e)
	})
}

// mallBuyPet 是商城买宠物（mallGoods 里 Pet 非 0 的条目）：积分预扣、宠物栏有位置才发货，
// 失败退分。宠是 79 级满属性玛蕾菲雅（mallPet 一节），转生用。
func (w *World) mallBuyPet(e *entity, g mallItem) {
	if e.pets.free() < 0 {
		w.sysMsg(e, "宠物栏满了，先腾出空位再买。", colorYellow)
		return
	}
	total := g.Price
	pointsNow := 0
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	n, err := w.db.AddPoints(ctx, e.char.AccountID, -total)
	cancel()
	pointsNow = n
	if errors.Is(err, store.ErrBadPoints) {
		w.sysMsg(e, fmt.Sprintf("积分不够，买「%s」要 %d 积分（现在 %d）。", g.Name, total, n), colorYellow)
		return
	}
	if err != nil {
		w.log.Warn("商城扣积分失败", "char", e.char.Name, "err", err)
		w.sysMsg(e, "扣积分失败，稍后再试。", colorYellow)
		return
	}
	pet := w.mallPet(g.Pet, g.Lv)
	if pet == nil {
		w.sysMsg(e, "商品坏了，请联系管理员。", colorYellow)
		w.db.AddPoints(context.Background(), e.char.AccountID, total) // 发不出货，退分
		return
	}
	pet.Owner = e.char.ID // 商城买的 MM 要记到购买人名下：宠物转生查 Owner（transTalk 的"并不是你的啊"）
	if w.addPet(e, pet) < 0 {
		w.sysMsg(e, "宠物栏满了，先腾出空位再买。", colorYellow)
		w.db.AddPoints(context.Background(), e.char.AccountID, total) // 退分
		return
	}
	w.petsChanged(e)
	defer w.sendPointsToAccount(e.char.AccountID)
	w.sysMsg(e, fmt.Sprintf("花费 %d 积分购买「%s」（Lv%d 满成长），剩余 %d 积分。", total, g.Name, pet.Level, pointsNow), colorYellow)
}

// mallPet 是商城卖的 79 级满属性玛蕾菲雅：成长率直接给喂满 25 条极品灵项链后的满石（ALLOCKPOINT 150，
// 体腕耐敏均匀 37/37/38/38——四色极品项链每条 +2，平均喂的转生配比最常用），档次最高档 5，等级 79
// （转生 petTransmigrate 要的等级）。最终数值固定（不逐级随机成长）：血 1400 / 攻 250 / 防 250 / 敏 189——
// 内部值按 battle.Derive 反推（Vital 20264 / Str·Tgh 20026 / Dex 18900），每次卖出的都一样。
// 转生公式 petTransAns 的五次方项：150/100=1.5 → 1.5⁵×1.3≈9.87，贡献 +9（成长 118 的只 +2）。
// 79 级最终数值 2026-12-17 调为 血 1405 / 攻 256 / 防 256 / 敏 199。
func (w *World) mallPet(enemyID, lv int) *Pet {
	en := w.game.Battle.Enemies[enemyID]
	if en == nil || w.game.Battle.Temps[en.TempNo] == nil {
		return nil
	}
	pet := w.petFromEnemy(en)
	if lv <= 0 {
		lv = 79
	}
	pet.Level = lv
	if lv == 1 { // 1 级发货（高成长宠系列）：成长率照模板标准（base），档次 0——宠物窗口的预计总成长正好是
		// 商品标签的 6.0/6.2/…/6.8（倍率中值 4.75%），升级实际成长在标签 ±0.1 随机浮动。初值照原版 grow×Alloc。
		pet.Alloc = w.game.Battle.Temps[en.TempNo].Base
		pet.Rank = 0
		grow := float64(w.game.Battle.Temps[en.TempNo].InitNum)
		pet.Vital, pet.Str, pet.Tgh, pet.Dex = int(grow*float64(pet.Alloc[0])), int(grow*float64(pet.Alloc[1])),
			int(grow*float64(pet.Alloc[2])), int(grow*float64(pet.Alloc[3]))
		pet.Born = &[4]int{pet.Vital, pet.Str, pet.Tgh, pet.Dex}
		pet.HP = w.petMaxHP(pet)
		return pet
	}
	pet.Alloc = [4]int{37, 37, 38, 38} // 喂满 25 条极品灵项链后的成长（总和 150）
	pet.Rank = 5                       // petLevelUp 的最高倍率档（以后升级照旧按档次随机成长）
	if pet.Level < len(w.game.Battle.LevelExp) {
		pet.Exp = w.game.Battle.LevelExp[pet.Level]
	}
	pet.Vital, pet.Str, pet.Tgh, pet.Dex = 19869, 20562, 20562, 19900 // 血 1405 / 攻 256 / 防 256 / 敏 199（battle.Derive 反推）
	pet.Born = &[4]int{pet.Vital, pet.Str, pet.Tgh, pet.Dex}
	pet.HP = w.petMaxHP(pet)
	return pet
}

// sendPoints 把账号积分发给客户端（PointInfo）：上线时与 GM 加减、商城扣积分后。
// 积分存在账号上（store 的 accounts.points），同账号的角色共用。
func (w *World) sendPoints(e *entity) {
	if e.client == nil || e.char.AccountID <= 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	n, err := w.db.GetPoints(ctx, e.char.AccountID)
	if err != nil {
		w.log.Warn("查积分失败", "char", e.name, "err", err)
		return
	}
	e.client.Send(&proto.PointInfo{Points: n})
}

// sendPointsToAccount 给某账号在线的所有角色发最新积分（GM 加减、商城扣积分后同步）。
func (w *World) sendPointsToAccount(accountID int64) {
	for _, p := range w.players {
		if p.char.AccountID == accountID {
			w.sendPoints(p)
		}
	}
}
