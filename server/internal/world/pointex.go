// 积分兑换 NPC（额外新功能，原版没有）：渔村（2000）61,67 的"积分兑换"。
// 对话弹选项窗口：宠物换积分 / 道具换积分（道具换积分先占位）。
// 宠物换积分：一转 140 级、实际每级成长 6.0 以上的宠物换 1 积分（加到账号上，同账号的角色共用），
// 选宠窗口里标出每只宠物能不能换，选完二次确认，确认后宠物回收、发积分。
package world

import (
	"context"
	"fmt"
	"strings"
	"time"

	"sa/server/internal/data"
)

// 积分兑换的窗口编号（npcWindow.seq）
const (
	pxMain     = 421 // 主选项：宠物换积分 / 道具换积分
	pxPetSel   = 422 // 选宠（petselect）
	pxPetAsk   = 423 // 二次确认
	pxItemTodo = 424 // 道具换积分：还没开放
)

// pointExGrowth100 是换积分要的最低实际每级成长（6.0，×100）：每级涨的体腕耐敏总和（与"预计"成长的合计同口径）。
const pointExGrowth100 = 600

// pointExReward 是每只符合条件的宠物换到的积分。
const pointExReward = 1

// pointExTalk 是玩家点了"积分兑换"（world.go Talk 的 PointEx case）。
// select 窗口的文案首行是选项前的正文行数（客户端 drawNpcWindow 按它算点击回传的选项序号，
// 同 quiz 的写法）；每行都控制在 40 半角宽以内不折行，行数才对得上。
func (w *World) pointExTalk(p, n *entity) {
	text := "6\n＜ 积分兑换 ＞\n\n一转140级、实际成长 6.0 以上\n的宠物每只可换 1 积分，积分存在\n账号上，同账号的角色共用。\n\n1.宠物兑换积分\n2.道具兑换积分（未开放）"
	w.sendWindow(p, n, "select", BtnCancel, pxMain, text)
}

// pointExReply 是选宠、确认等窗口的回传（npcwindow.go 的 PointEx case 调这里）。
func (w *World) pointExReply(p, n *entity, win *npcWindow, button int, input string) {
	cancel := func(text string) { w.sendWindow(p, n, "message", BtnOK, pxItemTodo, text) }
	switch win.seq {
	case pxMain: // 主选项：1 宠物换积分、2 道具换积分
		switch strings.TrimSpace(input) {
		case "1":
			w.pointExPetSelect(p, n)
		case "2":
			cancel("道具换积分还没开放，敬请期待。")
		}
	case pxPetSel: // 选宠：input 是宠物栏编号（从 1 起）
		i := data.Atoi(strings.TrimSpace(input)) - 1
		if button == BtnCancel || i < 0 || i >= PetSlots || p.pets.Pets[i] == nil {
			cancel("没有兑换任何宠物。")
			return
		}
		pet := p.pets.Pets[i]
		if !w.pointExPetOK(pet) {
			cancel(fmt.Sprintf("[%s]不符合条件（要一转140级、实际成长 6.0 以上）。", pet.displayName()))
			return
		}
		text := fmt.Sprintf("\n要把[%s]兑换成 %d 积分吗？\n\n宠物会消失，积分加在账号上。", pet.displayName(), pointExReward)
		w.sendWindow(p, n, "message", BtnYesNo, pxPetAsk, text)
		p.window.pet = i
	case pxPetAsk: // 二次确认：回收宠物、发积分
		if button != BtnYes {
			cancel("没有兑换任何宠物。")
			return
		}
		w.pointExConvert(p, win.pet)
	}
}

// pointExPetSelect 发选宠窗口：text 里按宠物栏顺序带上每只"可换/不可换"，客户端画在选择框里。
// 没有任何符合条件（可换）的宠物时不弹选宠框，直接谈话框说明，免得玩家点了没反应。
func (w *World) pointExPetSelect(p, n *entity) {
	marks := make([]string, PetSlots)
	any := false
	for i, pet := range p.pets.Pets {
		if pet == nil {
			marks[i] = "-"
			continue
		}
		if w.pointExPetOK(pet) {
			marks[i] = "可换"
			any = true
		} else {
			marks[i] = "不可换"
		}
	}
	if !any { // 一只可换的都没有：数一下宠物总数，把原因说清楚
		total := 0
		for _, pet := range p.pets.Pets {
			if pet != nil {
				total++
			}
		}
		if total == 0 {
			w.sendWindow(p, n, "message", BtnOK, pxItemTodo, "\n你的宠物栏里没有宠物，没法兑换积分。\n\n一转140级、实际成长 6.0 以上的宠物才能换 1 积分。")
		} else {
			w.sendWindow(p, n, "message", BtnOK, pxItemTodo, fmt.Sprintf("\n你带着 %d 只宠物，可惜没有一只能兑换积分。\n\n要一转140级、实际成长 6.0 以上才能换，可以在宠物窗口的扩展资料里看「实际」成长。", total))
		}
		return
	}
	w.sendWindow(p, n, "petselect", BtnCancel, pxPetSel, strings.Join(marks, "|"))
}

// pointExPetOK 是宠物能不能换：一转、140 级、实际每级成长 ≥ 6.0。
// 实际成长照宠物实际涨出来的算：转生宠物的 Born 是 1 级时的体腕耐敏，
// 每级成长 ×100 =（现在的体腕耐敏总和 − 1 级时的）÷（等级 − 1），与"预计"（成长率×档次倍率的合计）同口径。
func (w *World) pointExPetOK(pet *Pet) bool {
	if pet.Trans != 1 || pet.Level < MaxLevel || pet.Born == nil {
		return false
	}
	n := pet.Level - 1
	if n <= 0 {
		return false
	}
	born := *pet.Born
	sum := pet.Vital + pet.Str + pet.Tgh + pet.Dex - born[0] - born[1] - born[2] - born[3]
	return float64(sum)/float64(n)*100 >= float64(pointExGrowth100) // sum/n 是原始每级成长，×100 与常量比
}

// pointExConvert 收走宠物、给账号加积分（同账号在线的角色同步最新积分）。
func (w *World) pointExConvert(p *entity, slot int) {
	pet := p.pets.Pets[slot]
	if pet == nil {
		return
	}
	name := pet.displayName()
	if p.pets.Ride == slot {
		w.dismount(p)
	}
	w.removePet(p, slot)
	w.petsChanged(p)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	n, err := w.db.AddPoints(ctx, p.char.AccountID, pointExReward)
	cancel()
	if err != nil {
		// 理论上到不了这里（加 1 不会扣成负数），但宠物已经收走了：保守起见还回去（骑乘不自动恢复，与交易收宠一致）
		p.pets.Pets[slot] = pet
		w.petsChanged(p)
		w.sysMsg(p, "发放积分失败，宠物已还给你。", colorRed)
		return
	}
	w.sendPointsToAccount(p.char.AccountID)
	w.sysMsg(p, fmt.Sprintf("[%s]已兑换成 %d 积分，账号现在共 %d 积分。", name, pointExReward, n), colorYellow)
	w.log.Info("积分兑换", "char", p.name, "account", p.char.AccountID, "pet", name, "points", n)
}
