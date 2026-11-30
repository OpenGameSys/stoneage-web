// 积分商城（额外新功能，原版没有）：右下角商城按钮打开的多 tab 窗口，点"购买"送 MallBuy。
// 服务端照白名单发货（客户端只送道具号，价格在服务端定，防止改包 0 元购任意道具）。
package world

import (
	"fmt"

	"sa/server/internal/data"
)

// mallGoods 是石币商城的商品清单（目前只有豪华船生鱼片，0 石币）。
var mallGoods = map[int]int{ // 道具号 → 石币价
	12808: 0, // 豪华船生鱼片（itemset6 ID=12808，原价 10）
}

// MallBuy 处理商城购买：item/count 都在白名单与合理范围内才发货，石币不够拒绝。
func (w *World) MallBuy(charID int, item, count int) {
	w.Do(func() {
		e := w.players[charID]
		if e == nil {
			return
		}
		w.log.Info("商城购买请求", "char", e.char.Name, "item", item, "count", count)
		price, ok := mallGoods[item]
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
		total := price * count
		if e.char.Gold < total {
			w.sysMsg(e, fmt.Sprintf("石币不够，买 %d 个「%s」要 %d 石币。", count, def.Name, total), colorYellow)
			return
		}
		free := 0
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			if e.inv[i] == nil {
				free++
			}
		}
		if free == 0 {
			w.sysMsg(e, "道具栏满了，先腾出空位再买。", colorYellow)
			return
		}
		if count > free {
			count = free // 同 shopBuy：按空格数买
		}
		for range count {
			if w.addItem(e.inv, w.newItem(def)) < 0 {
				break
			}
			w.sysMsg(e, "获得"+def.Name, colorYellow)
		}
		e.char.Gold -= total
		w.itemsChanged(e)
	})
}
