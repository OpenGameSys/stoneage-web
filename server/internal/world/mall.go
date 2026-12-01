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
var mallGoods = map[int]mallItem{
	12808: {Price: 0, Coin: true},  // 豪华船生鱼片（itemset6 ID=12808，原价 10）：石币 0
	24151: {Price: 10, Coin: false}, // 福利lv5弓（30 天有效期，ExpDays=30）：积分 10
	32810: {Price: 10, Coin: false}, // 年兽礼盒（随机一只年兽）：积分 10
	2240:  {Price: 50, Coin: false}, // 宠技罐头（习得撕裂伤口1，Argument=615）：积分 50
}

type mallItem struct {
	Price int  // 价格（石币或积分）
	Coin  bool // true 石币、false 积分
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
		def := w.game.Items[item]
		if def == nil {
			return
		}
		total := g.Price * count
		pointsNow := 0 // 积分购买时扣完的余额（给最后的提示用）
		if g.Coin { // 石币：存在角色上
			if e.char.Gold < total {
				w.sysMsg(e, fmt.Sprintf("石币不够，买 %d 个「%s」要 %d 石币。", count, def.Name, total), colorYellow)
				return
			}
		} else { // 积分：存在账号上，同账号的角色共用；扣成负数拒绝
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			n, err := w.db.AddPoints(ctx, e.char.AccountID, -total)
			cancel()
			pointsNow = n
			if errors.Is(err, store.ErrBadPoints) {
				w.sysMsg(e, fmt.Sprintf("积分不够，买 %d 个「%s」要 %d 积分（现在 %d）。", count, def.Name, total, n), colorYellow)
				return
			}
			if err != nil {
				w.log.Warn("商城扣积分失败", "char", e.char.Name, "err", err)
				w.sysMsg(e, "扣积分失败，稍后再试。", colorYellow)
				return
			}
			defer w.sendPointsToAccount(e.char.AccountID) // 扣完给同账号在线的角色推最新积分
		} // g.Price==0 且非石币：福利商城免费领取，不扣任何货币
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
