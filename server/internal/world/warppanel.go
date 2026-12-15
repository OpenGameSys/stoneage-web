// 羽毛传送（额外新功能，原版没有）：客户端右下角"精灵的羽毛"按钮打开传送面板（练级 / 村庄两页），
// 点一个链接就送 WarpPanel，服务端照下面的白名单表传送。普通玩家可用（不走 GM 指令），战斗中拒绝。
package world

import (
	"fmt"
	"strings"
)

// warpSpot 是传送面板的一个目的地：面板上的 key（客户端发送的 target）→ 楼层与坐标。
// 村庄的落点没有硬编码，开机时从 w.towns（GM /town2 的清单：记录点 / 长老的位置）按名字查。
type warpSpot struct {
	name        string // 聊天提示用
	floor, x, y int    // town 不为空时忽略 x、y
	town        string // w.towns 里的村庄名（前缀匹配，取第一个）
}

// warpSpots 是传送面板的全部目的地（练级页：低/中/高三个等级段；村庄页渔村排第一）。
// 练级点的坐标都验证过可走；洞口 / 入口那一格本身常是地图传送点（mapwarp），但传送落位
// （placeOnFloor）不触发地图传送，走出去再走回来才会进洞，所以落在入口上没问题。
var warpSpots = map[string]warpSpot{
	// ---- 练级：低等级（1～40）----
	// 柯奥山小洞窟（北岛萨伊那斯 327,633 进门）1 楼入口（11001,0,43，mapwarp 落点）
	"lv.keao": {name: "柯奥山小洞窟", floor: 11001, x: 0, y: 43},
	// 阿布的洞窟地下１楼：萨伊那斯 (190,365) 进门的落点（10001,40,3），"刚进门口位置"，门口有护士加血
	"lv.abu": {name: "阿布的洞窟", floor: 10001, x: 40, y: 3},
	// 奇努伊海底通路：萨伊那斯 (666,235) 进门的落点（31401,12,2）——私服新手热门
	"lv.haidi": {name: "奇努伊海底通路", floor: 31401, x: 12, y: 2},
	// ---- 练级：中等级（40～80）----
	// 五兄弟的山寨：吉鲁岛 (343,191) 进门 1 楼入口（31701,29,49）
	"lv.wubr1": {name: "五兄弟洞窟", floor: 31701, x: 29, y: 49},
	// 五兄弟 6 楼灰龙挂机点（35,24；6 楼 44,74 的 warp 落点不可走，直接传到挂机点）
	"lv.wubr6": {name: "五兄弟洞窟地下6楼", floor: 31706, x: 35, y: 24},
	// 北吉鲁矿山：吉鲁岛 (247,222) 是进门 warp 点，落在旁边一格
	"lv.kuang": {name: "北吉鲁矿山", floor: 300, x: 248, y: 222},
	// 吉鲁采石场：吉鲁岛 (239,98) 进门 1 楼入口（31901,0,43）
	"lv.caishi": {name: "吉鲁采石场", floor: 31901, x: 0, y: 43},
	// ---- 练级：高等级（80 以上、转生后）----
	// 五十年前的波拉岛（213,333）——转生后主力点。落点在区域 659（布林帖斯一伙，组内权重 90，
	// 其中"英雄岛后传布林帖斯LV120"敌人表实际等级是 140）；原来落在 (212,309) 的 1V辛普洛斯
	// BOSS 区（区域 915，ZOrder 100：只有辛普洛斯 / 加格 / 史多拉奇顿），遇不到雷龙
	"lv.bola": {name: "五十年前的波拉岛", floor: 500, x: 213, y: 333},
	// 凯菈村附近（154,86）：落点在区域 860（Z20），组内权重 180/200 出蒙哥拉斯2（121-125，防 3.3 万）——
	// 100 级打不动的硬怪点，留给冲级玩家；软怪点（玛斯贝卡 / 布依伦斯）另设 lv.kaila100
	"lv.kaila": {name: "凯菈村附近", floor: 7402, x: 154, y: 86},
	// 凯菈村北边（40,35）：区域 855（Z1，无高优先级区域覆盖），只有风村玛斯贝卡（101-105，防 1.46 万）
	// 与布依伦斯（106-110）——100 级练级点。原来落 (150,30)，那片 15x15 全是不可走的水面（玩家传过去动不了），
	// 改到西北边的开阔草地（周围 5x5 都可走，遇敌区域不变）
	"lv.kaila100": {name: "凯菈村北边", floor: 7402, x: 40, y: 35},
	// 亚伊欧城区（风城所在大陆，13,81）：立杜鲁斯（65-75，防 1.6 万）+ 巴克亚司 65-75 整图都是
	// （区域 743 x1-399 y1-399）——80 级练级点。到达链：西方沙漠 60004 → 701 → 702/703 → 704
	"lv.fengcheng": {name: "亚伊欧城区", floor: 704, x: 13, y: 81},
	// ---- 村庄（town 照 w.towns 的名字前缀查落点；名字以 w.towns 建出来的为准）----
	"town.yu":     {name: "玛丽娜丝渔村", town: "玛丽娜丝渔村"},
	"town.sam":    {name: "萨姆吉尔村", town: "萨姆吉尔村"},
	"town.jiajia": {name: "加加村", town: "加加村"},
	"town.kalu":   {name: "卡鲁它那村", town: "卡鲁它那村"},
	"town.keao":   {name: "柯奥村", town: "柯奥村"},
	"town.keerke": {name: "柯尔克村", town: "柯尔克村"},
	"town.huote":  {name: "霍特尔村", town: "霍特尔村"},
	"town.katan":  {name: "卡坦村", town: "卡坦村"},
	"town.tamu":   {name: "塔姆塔姆村", town: "塔姆塔姆村"},
	"town.duoduo": {name: "多多村", town: "多多村"},
	"town.wulu":   {name: "乌鲁力村", town: "乌鲁力村"},
	"town.qikaka": {name: "奇喀喀村", town: "奇喀喀村"},
	"town.dana":   {name: "达那村", town: "达那村"},
	"town.qinuyi": {name: "奇努伊村", town: "奇努伊村"},
	"town.mengda": {name: "蒙达村", town: "蒙达村"},
	"town.yidian": {name: "伊甸园", town: "伊甸园"},
	// ---- 塔耳塔地城（伊甸园地城，earth 7100..7112）：入口 + 四大区 + 中央区。原版任务剧情图
	// （encount.txt 没有这些楼层的遇敌区域，进去遇不到怪）。落点是各层验证过的开阔可走格 ----
	"dgn.tarta":  {name: "塔耳塔地城入口", floor: 7100, x: 14, y: 13},
	"dgn.tartaSE": {name: "塔耳塔地城东南区", floor: 7105, x: 23, y: 24},
	"dgn.tartaNE": {name: "塔耳塔地城东北区", floor: 7107, x: 15, y: 14},
	"dgn.tartaNW": {name: "塔耳塔地城西北区", floor: 7109, x: 15, y: 15},
	"dgn.tartaSW": {name: "塔耳塔地城西南区", floor: 7111, x: 19, y: 23},
	"dgn.tartaC":  {name: "塔耳塔地城中央区", floor: 7112, x: 15, y: 20},
	"town.huo":    {name: "弗烈顿火城", town: "弗烈顿火城"},
	"town.feng":   {name: "亚伊欧风城", town: "亚伊欧风城"},
	"town.nike":   {name: "尼克斯水城", floor: 7200, x: 60, y: 63}, // 伊甸园水城（村名不在 w.towns 记录点清单里，直接给坐标：城中央开阔格）
	// ---- 转生打原石（MM 宝箱转宠：四原石从精灵王-白○○灵75 打，group 838..841，都是 75 级）----
	// 伊甸园试炼洞窟 1..4 层与地下秘密通道；1 层落点 (21,10)（原来的 (25,25) 是不可走的封闭格，周围 0 格可走）
	"ore.60308": {name: "试炼洞窟第一层", floor: 60308, x: 21, y: 10},
	// 地原石（精灵王-白空手地灵75，enemy 1669，group 838）；(40,16) 是 1→2 层 mapwarp 落点
	"ore.60309": {name: "试炼洞窟第二层（地原石）", floor: 60309, x: 40, y: 16},
	// 水原石（精灵王-白空手水灵75，enemy 1670，group 839）；(25,49) 是 2→3 层 mapwarp 落点
	"ore.60310": {name: "试炼洞窟第三层（水原石）", floor: 60310, x: 25, y: 49},
	// 火原石（精灵王-白空手火灵75，enemy 1671，group 840）；(11,31) 是 3→4 层 mapwarp 落点
	"ore.60311": {name: "试炼洞窟第四层（火原石）", floor: 60311, x: 11, y: 31},
	// 风原石（精灵王-白空手风灵75，enemy 1672，group 841）
	"ore.60047": {name: "地下秘密通道（风原石）", floor: 60047, x: 40, y: 30},
	// ---- 灵石（MM 转宠的四灵石：带专属灵项链在四大洞窟一楼遇灵兽人龙，enemy 1661..1664，group 830..833，
	// 绿/蓝在神秘之境 555 与法王巢穴 558 也随机出；四灵石 19625..19628 做成灵项链后是宠物转生的收走道具）----
	// 落点都是野外进一楼的入口格（npcgen_warp 的落点，验证过可走）
	"ore.liuli":  {name: "琉璃的洞窟一楼（地灵石·绿人龙）", floor: 21001, x: 4, y: 3},
	"ore.biqing": {name: "碧青的洞窟一楼（水灵石·蓝人龙）", floor: 21201, x: 61, y: 46},
	"ore.shenhong": {name: "深红的洞窟一楼（火灵石·红人龙）", floor: 30001, x: 29, y: 14},
	"ore.xuanhuang": {name: "玄黄的洞窟一楼（风灵石·黄人龙）", floor: 11201, x: 29, y: 79},
	// ---- 材料矿区（额外新功能）：矿区（10601）东南角划出的专属矿区，遇敌固定出
	// 3 只 140骷髅龙 + 2 只 140狂怒的海盗（battle/enemy.go fixedGroups，区域 1300），它们掉铁·铜矿 ----
	"mat.kuang": {name: "矿区挖矿", floor: 10601, x: 28, y: 49},
}

// WarpPanel 处理传送面板的请求：target 是 warpSpots 的 key（客户端只送面板上有的），
// 战斗中拒绝；落点照 GM /warp 的路径（placeOnFloor）传送，队员跟着队长一起传。
func (w *World) WarpPanel(charID int, target string) {
	w.Do(func() {
		e := w.players[charID]
		if e == nil {
			return
		}
		s, ok := warpSpots[target]
		if !ok {
			return // 不在白名单里（面板上没有的 key）不传送
		}
		if e.fight != nil {
			w.sysMsg(e, "战斗中不能传送。", colorYellow)
			return
		}
		fl, x, y := s.floor, s.x, s.y
		if s.town != "" { // 村庄：落点用记录点（w.towns，开机从记录点 NPC 的资料建）
			i := -1
			for k, t := range w.towns {
				if strings.HasPrefix(t.name, s.town) {
					i = k
					break
				}
			}
			if i < 0 {
				w.sysMsg(e, "没有找到%s的传送点。", colorYellow)
				return
			}
			fl, x, y = w.towns[i].at.Floor, w.towns[i].at.X, w.towns[i].at.Y
		}
		fo := w.game.Floors[fl]
		if fo == nil || !fo.In(x, y) {
			w.sysMsg(e, "传送点无效（%s）。", colorYellow)
			return
		}
		w.placeOnFloor(e, fl, x, y, e.dir)
		w.sysMsg(e, fmt.Sprintf("精灵的羽毛带你飞到了%s (%d,%d)。", fo.Name, x, y), colorYellow)
	})
}
