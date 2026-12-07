// 属性重置（额外新功能）：状态窗口的「重置属性」按钮，免费把人物的地水火风 10 点重新分配。
// 校验照新建角色（data/newchar.go 的 NewCharOptions 校验）：总和正好 10、最多两种属性、相克的
// 地火 / 水风不能同时有点。只动人物自身属性（装备的属性加成在 stats() 里另算，不受影响）。
package world

import (
	"fmt"

	"sa/server/internal/proto"
)

// AttrReset 处理客户端的重置请求：校验通过就写四项属性并刷新状态窗口。
func (w *World) AttrReset(charID, earth, water, fire, wind int) {
	w.Do(func() {
		e := w.players[charID]
		if e == nil {
			return
		}
		v := [4]int{earth, water, fire, wind}
		sum, cnt := 0, 0
		for _, a := range v {
			if a < 0 || a > 10 {
				return
			}
			sum += a
			if a > 0 {
				cnt++
			}
		}
		bad := func(msg string) { w.sysMsg(e, msg, colorYellow) }
		switch {
		case sum != 10:
			bad("属性点数必须正好分配 10 点。")
		case cnt > 2:
			bad("最多只能选两种属性。")
		case earth > 0 && fire > 0, water > 0 && wind > 0:
			bad("相克的属性不能同时选择。")
		case e.fight != nil:
			bad("战斗中不能重置属性。")
		case e.trade != nil || e.stall != nil || e.buying != nil:
			bad("交易中不能重置属性。")
		default:
			c := &e.char
			c.Earth, c.Water, c.Fire, c.Wind = earth, water, fire, wind
			w.sendStatus(e)
			w.saveProgress(e)
			w.sysMsg(e, fmt.Sprintf("属性重置为 地%d 水%d 火%d 风%d。", earth, water, fire, wind), colorYellow)
		}
	})
}

// 编译期确认协议消息存在（AttrReset 由 protogen 生成）。
var _ = proto.AttrReset{}
