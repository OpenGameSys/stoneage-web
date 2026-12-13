package world

import (
	"fmt"
	"strings"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// 第二批地图上的道具（item_event.c）：
//
//	ITEM_MysteriousGift   "N|敌人编号|…"：随机一种敌人变成宠物给你（同捕获）；宠物栏满了不用掉
//	ITEM_Refresh          地图上没有作用（"什麽也没发生。"），整叠用掉
//	ITEM_Luck             凶 / 一般 / 小吉 / 中吉 / 大吉 → 运气 1..5
//	ITEM_Gold             加石币（超过上限的没了）；ITEM_AddFame 加声望
//	ITEM_useSkup          可分配点数 +1
//	ITEM_useNoenemy       驱魔：约 6 分钟不遇敌；ITEM_useEncounter 诱魔：原地每隔几秒遇敌，走动或传送就停
//	ITEM_useDeathcounter  奇怪的石头 / 恶魔宝石：原地遇敌（石头只在参数的楼层有效，宝石有次数）
//	ITEM_useMaxRedSocks / New  圣诞袜：随机给一样礼物
//	ITEM_changePetOwner   原版解除交易来的宠物的改名锁；这里的宠物都是自己的，只说话
// 乌力化（PETSKILL_BecomePig）的地图部分也在这里：characters.pig 是剩下的秒数。

// pigSprite 是乌力的形象（CHAR_BECOMEPIG_BBI 的预设）。
const pigSprite = 100250

func (w *World) useItem2(e *entity, slot int, def *data.ItemDef, pet *Pet) {
	switch def.UseFunc {
	case "ITEM_MysteriousGift":
		w.mysteriousGift(e, slot, def)
	case "ITEM_Refresh":
		w.sysMsg(e, "什麽也没发生。", colorWhite)
		e.inv[slot] = nil // 原版地图上也把整叠用掉
		w.itemsChanged(e)
	case "ITEM_Luck":
		w.useLuck(e, slot, def)
	case "ITEM_Gold":
		n := data.Atoi(def.Argument)
		e.char.Gold = min(maxGold(e.char.Trans), e.char.Gold+n)
		w.sysMsg(e, fmt.Sprintf("你的石币增加%dS", n), colorYellow)
		w.useUp(e, slot)
		w.itemsChanged(e)
	case "ITEM_AddFame":
		n, old := data.Atoi(def.Argument), e.char.Fame
		w.earnFame(e, n*100)
		w.sysMsg(e, fmt.Sprintf("声望点数提升%d,目前你的声望是%d!", n, old/100+n), colorYellow)
		w.useUp(e, slot)
		w.itemsChanged(e)
	case "ITEM_useSkup":
		e.char.Points++ // CHAR_SKILLUPPOINT + 1
		w.sysMsg(e, "你感受到自己的能力被提升了。", colorWhite)
		w.useUp(e, slot)
		w.itemsChanged(e)
	case "ITEM_TransReset5":
		w.useTransReset5(e, slot, def)
	case "ITEM_useNoenemy":
		e.noenemy = 6 // setNoenemy：重设为 6（每分钟减一），不累加
		w.sysMsg(e, "你感受到周边的杀气消失了。", colorWhite)
		w.useUp(e, slot)
		w.itemsChanged(e)
	case "ITEM_randEnemyEquipOne":
		w.useRandEnemyOne(e, slot, def)
	case "ITEM_useEncounter":
		e.stay = true
		w.sysMsg(e, "你感受到周边突然充满杀气！", colorYellow)
		w.useUp(e, slot)
		w.itemsChanged(e)
	case "ITEM_useDeathcounter":
		w.deathCounter(e, slot, def)
	case "ITEM_useMaxRedSocks":
		w.redSocks(e, slot, def)
	case "ITEM_useMaxRedSocksNew":
		w.redSocksNew(e, slot, def)
	case "ITEM_usePetBox": // 额外新功能（MM宝箱）：用掉后得到一只敌人等级范围内的宠物（argument: 敌人编号）
		w.petBox(e, slot, def)
	case "ITEM_useFrogPetBox": // 额外新功能（里昂蛙骑宠宝箱）：给 1 级里昂蛙 + 里昂蛙骑宠证（argument: 敌人编号）
		w.frogPetBox(e, slot, def)
	case "ITEM_useOtherEditBase": // 灵项链（19629..19632 极品 / 19672..19687 变异）：喂给宠物，按道具的修改值提升它的成长率
		// （ITEM_useOtherEditBase：MODIFY_ATK/DEF/QUICK/HP 加到 CHAR_ALLOCPOINT 的腕 / 耐 / 敏 / 体）。
		// 成长总和的上限 150 与转宠公式（petTransAns 的 total1）对齐；项链转宠时会被精灵王收走。
		w.useOtherEditBase(e, slot, def, pet)
	case "ITEM_NewbieRideGift":
		w.newbieRideGift(e, slot)
	case "ITEM_NewbieGiftBox": // 额外新功能（新手礼盒，福利商店免费领）：打开给整套新手套装 + 回复药
		w.newbieGiftBox(e, slot)
	case "ITEM_PointReset": // 额外新功能（洗点石）：等级不清零，已分配的四项点数全部收回重新加
		w.pointReset(e, slot)
	case "ITEM_useRenameItem":
		w.renameList(e, slot, 0) // 先不用掉，改名成功才扣次数
	case "ITEM_WaterWordStatus":
		w.useWaterBreath(e, slot, def)
	case "ITEM_changePetOwner":
		if pet == nil {
			w.sysMsg(e, "这只能用在宠物身上喔。", colorYellow)
		} else {
			w.sysMsg(e, "这只宠物本来就是你的，并不需要使用这个呀。", colorYellow)
		}
	}
}

// tickPig 是 CONNECT_SysEvent_Loop 的乌力化计时：不在战斗中每 10 秒减 1 并报时；每 60 秒（战斗中也算）减 10，
// 到 0 以下时（不在战斗中）变回来："乌力化失效了。"。
func (w *World) tickPig(e *entity, minute bool) {
	c := &e.char
	if c.Pig <= 0 {
		return
	}
	if !minute {
		if e.fight == nil {
			c.Pig--
			w.sysMsg(e, fmt.Sprintf("乌力时间:%d秒", c.Pig), colorWhite)
		}
		return
	}
	if c.Pig-1 <= 0 {
		c.Pig = 0
		if e.fight == nil {
			c.Pig = -1
			w.updateSprite(e)
			w.sysMsg(e, "乌力化失效了。", colorWhite)
			w.saveProgress(e)
		}
		return
	}
	c.Pig -= 10
}

func (w *World) mysteriousGift(e *entity, slot int, def *data.ItemDef) {
	p := strings.Split(def.Argument, "|")
	n := min(20, data.Atoi(p[0]), len(p)-1)
	if n <= 0 || w.game.Battle == nil {
		return
	}
	if e.pets.free() < 0 {
		w.sysMsg(e, "宠物已满！！", colorYellow)
		return
	}
	en := w.game.Battle.Enemies[data.Atoi(p[1+w.rnd.IntN(n)])]
	if en == nil {
		return
	}
	pet := w.petFromEnemy(en)
	w.addPet(e, pet)
	w.sysMsg(e, "拿到"+pet.Name, colorYellow)
	w.useUp(e, slot)
	w.petsChanged(e)
	w.itemsChanged(e)
}

func (w *World) useLuck(e *entity, slot int, def *data.ItemDef) {
	names := []string{"凶", "一般", "小吉", "中吉", "大吉"}
	i := 0 // 原版找不到时越界成 6，这里当作凶
	for k, s := range names {
		if strings.Contains(def.Argument, s) {
			i = k
			break
		}
	}
	e.char.Luck = i + 1
	w.sysMsg(e, "你现在的运气为"+names[i], colorYellow)
	w.useUp(e, slot)
	w.itemsChanged(e)
}

// deathCounter 是 ITEM_UseDeathCounter：奇怪的石头（参数是楼层）只在那些楼层原地遇敌；恶魔宝石（没有参数）有次数（damagebreak）。
func (w *World) deathCounter(e *entity, slot int, def *data.ItemDef) {
	it := e.inv[slot]
	spend := func(gone string) {
		if def.Uses == -1 || def.Uses-it.Used-1 < 1 {
			if gone != "" {
				w.sysMsg(e, gone, colorYellow)
			}
			w.useUp(e, slot)
		} else {
			it.Used++
		}
		w.itemsChanged(e)
	}
	if def.Argument != "" {
		ok := false
		for _, s := range strings.Split(def.Argument, "|") {
			ok = ok || data.Atoi(s) == e.floor
		}
		spend(def.Name + "消失了。")
		if !ok {
			w.sysMsg(e, "没有发生任何事情！", colorYellow)
			return
		}
		e.stay = true
		w.sysMsg(e, "你身边笼罩阴暗气息！", colorYellow)
		return
	}
	if def.Uses == -1 {
		spend("")
		return
	}
	spend("道具 " + def.Name + "消失了。")
	e.stay = true
	w.sysMsg(e, "你感受到周边突然充满杀气！", colorYellow)
}

// redSocks 是 ITEM_useMaxRedSocks：参数是可以用的那一天（unix 时间，可用 24 小时），期间内随机给一样礼物。
func (w *World) redSocks(e *entity, slot int, def *data.ItemDef) {
	start := int64(data.Atoi(def.Argument))
	now := w.now().Unix()
	switch {
	case now < start:
		d := start - now
		w.sysMsg(e, fmt.Sprintf("%s还差%d天%d小时%d分%d秒才可使用!", def.Name, d/86400, d%86400/3600, d%3600/60, d%60), colorYellow)
		return
	case now > start+86400:
		w.sysMsg(e, def.Name+"使用期限已过!", colorYellow)
		return
	}
	present := []int{13061, 13062, 13063, 13064, 13088, 13089, 13090, 13091, 14756, 17256, 13092, 19692, 20594}
	r, k := w.rnd.IntN(100), w.rnd.IntN(8)
	switch {
	case r > 70:
		k = 10 + w.rnd.IntN(3)
	case r > 60:
		k = 8 + w.rnd.IntN(2)
	}
	e.inv[slot] = nil
	w.giveGift(e, present[k])
}

// redSocksNew 是 ITEM_useMaxRedSocksNew："N|道具编号|…"：先用掉整叠，再随机给其中一样。
func (w *World) redSocksNew(e *entity, slot int, def *data.ItemDef) {
	p := strings.Split(def.Argument, "|")
	n := min(20, data.Atoi(p[0]), len(p)-1)
	e.inv[slot] = nil
	if n <= 0 {
		w.itemsChanged(e)
		return
	}
	w.giveGift(e, data.Atoi(p[1+w.rnd.IntN(n)]))
}

// petBox 是 ITEM_usePetBox（额外新功能，MM宝箱）：argument 是敌人编号，用掉后得到一只
// 该敌人等级范围内的宠物（宠物栏满了不用掉）。开出来的宠物是最极品的三维成长：ALLOCPOINT 照
// ENEMY_createEnemy 的满随机（每项 +2、再全给 +10），档次拉到最高档 5（petLevelUp 的 5.5..6.0 倍率）。
// 宝箱照 ITEM_useMaxRedSocksNew 的整叠先扣。
func (w *World) petBox(e *entity, slot int, def *data.ItemDef) {
	en := w.game.Battle.Enemies[data.Atoi(strings.Split(def.Argument, "|")[0])]
	if en == nil || w.game.Battle.Temps[en.TempNo] == nil {
		w.sysMsg(e, "宝箱坏了，什么也没有。", colorWhite)
		return
	}
	pet := w.petFromEnemy(en)
	pet.Owner = e.char.ID // 宝箱开出来的 MM 要记到开箱人名下：宠物转生查 Owner（transTalk 的"并不是你的啊"）
	// 最极品：ALLOCPOINT 照满随机的上限重算（原版每项 ±2、再随机 +10；这里全取 +2、10 点按 3/3/2/2 分），
	// 初始三维按同样的满配 grow 重算，档次最高档 5（petLevelUp 用 5.5..6.0 倍率）
	base := w.game.Battle.Temps[en.TempNo].Base
	grow := float64(en.LvMin-1)*float64(w.game.Battle.Temps[en.TempNo].LvUpPoint) + float64(w.game.Battle.Temps[en.TempNo].InitNum)
	for i, add := range []int{3, 3, 2, 2} {
		pet.Alloc[i] = base[i] + 2 + add
	}
	pet.Vital, pet.Str, pet.Tgh, pet.Dex = int(grow*float64(pet.Alloc[0])), int(grow*float64(pet.Alloc[1])), int(grow*float64(pet.Alloc[2])), int(grow*float64(pet.Alloc[3]))
	pet.Born = &[4]int{pet.Vital, pet.Str, pet.Tgh, pet.Dex}
	pet.Rank = 5
	pet.HP = w.petMaxHP(pet)
	if w.addPet(e, pet) < 0 {
		w.sysMsg(e, "宠物栏的空位不够！", colorYellow)
		return
	}
	w.useUp(e, slot)
	w.petsChanged(e)
	w.itemsChanged(e) // 宝箱已用掉：道具栏要发给客户端并存档（漏了的话客户端还看到箱子）
	w.sysMsg(e, fmt.Sprintf("从宝箱里跳出了一只%s（Lv%d，极品成长）！", pet.Name, pet.Level), colorYellow)
}

// frogPetBox 是 ITEM_useFrogPetBox（额外新功能，里昂蛙骑宠宝箱）：argument 是"敌人编号[|证书道具ID]"，
// 用掉后得到一只 1 级宠物和一张骑宠证（argument 只写敌人编号时给里昂蛙骑宠证 32806，RIDE_PET25；
// 写两个参数时（白金飞骑宠套装宝箱 32809）给第二参数指定的证书；写 0 不给证书——金色加格宝箱 32811）。
// 宠物与道具任一处放不下都不用掉（petBox 的极品成长做法）。
func (w *World) frogPetBox(e *entity, slot int, def *data.ItemDef) {
	arg := strings.Split(def.Argument, "|")
	en := w.game.Battle.Enemies[data.Atoi(arg[0])]
	if en == nil || w.game.Battle.Temps[en.TempNo] == nil {
		w.sysMsg(e, "宝箱坏了，什么也没有。", colorWhite)
		return
	}
	// 骑宠证放不下先退出（宠物不生成，宝箱不用掉）；证书 ID 可由第二个参数指定，默认里昂蛙骑宠证；
	// 第二参数是 0 时不给证书（金色加格宝箱 32811：只给宠）
	certID := 32806
	if len(arg) > 1 {
		certID = data.Atoi(arg[1])
	}
	var cert *data.ItemDef
	if certID > 0 {
		cert = w.game.Items[certID]
		if cert == nil {
			w.sysMsg(e, "宝箱坏了，什么也没有。", colorWhite)
			return
		}
	}
	free := -1
	needFree := 1 // 宠物要的空位之外，证书还要占一格
	if cert != nil {
		needFree = 2
	}
	for i := data.EquipSlots; i < data.ItemSlots; i++ { // 证书要放背包（格 9 起），装备格不放
		if e.inv[i] == nil {
			needFree--
			if needFree == 0 {
				free = i
				break
			}
		}
	}
	if free < 0 {
		w.sysMsg(e, "道具栏的空位不够！", colorYellow)
		return
	}
	pet := w.petFromEnemy(en)
	pet.Owner = e.char.ID // 开出来的 MM 要记到开箱人名下（transTalk 查 Owner）
	pet.VariableAI = battle.MaxVariableAI // 宝箱开的宠直接忠诚满 100（新人买了就能骑，不用再喂忠诚）
	// 成长拉满（额外新功能）：ALLOCPOINT 固定为模板 Base（配比已直接调进模板数值），初始三维按同配比重算，
	// 不再随机。四只宝箱宠的模板 Base 都调到预计总成长 5.30（攻+防+敏+血成长/100，档次倍率取中值 4.75）：
	// 里昂蛙 39/31/36/17、白金飞 25/33/22/32、金色加格 25/37/6/44（攻 2.16、敏 2.21、血 9.7）、火蒙奇 25/44/19/24。
	if t := w.game.Battle.Temps[en.TempNo]; t != nil {
		grow := float64(en.LvMin-1)*float64(t.LvUpPoint) + float64(t.InitNum)
		copy(pet.Alloc[:], t.Base[:])
		pet.Vital = int(grow * float64(pet.Alloc[0]))
		pet.Str = int(grow * float64(pet.Alloc[1]))
		pet.Tgh = int(grow * float64(pet.Alloc[2]))
		pet.Dex = int(grow * float64(pet.Alloc[3]))
		pet.Born = &[4]int{pet.Vital, pet.Str, pet.Tgh, pet.Dex}
		pet.HP = w.petMaxHP(pet)
	}
	if w.addPet(e, pet) < 0 {
		w.sysMsg(e, "宠物栏的空位不够！", colorYellow)
		return
	}
	w.useUp(e, slot) // 先扣宝箱（道具栏腾出了正好一格）
	msg := fmt.Sprintf("获得一只%s（Lv%d）！", pet.Name, pet.Level)
	if cert != nil {
		e.inv[free] = w.newItem(cert)
		msg = fmt.Sprintf("获得一只%s（Lv%d）和【%s】！", pet.Name, pet.Level, cert.Name)
	}
	w.itemsChanged(e)
	w.petsChanged(e)
	w.sysMsg(e, msg, colorYellow)
}

// giveGift：礼物（ITEM_makeItemAndRegist + CHAR_addItemSpecificItemIndex）；放不下时袜子照样没了。
func (w *World) giveGift(e *entity, id int) {
	gd := w.game.Items[id]
	switch {
	case gd == nil:
		w.sysMsg(e, "礼物无效!", colorWhite)
	case w.addItem(e.inv, w.newItem(gd)) < 0:
		w.sysMsg(e, "礼物置放栏位错误!", colorWhite)
	default:
		w.sysMsg(e, "拿到"+gd.Name, colorYellow)
	}
	w.itemsChanged(e)
}

// rideGiftPets 是新手骑宠礼包送的两种骑宠的敌人编号（都是骑宠名单里的原形象，Lv1-3）：前 4 个是
// 四色老虎（CommonPetList：红格鲁西斯、绿贝鲁卡、金金格萨贝鲁、黄贝鲁伊卡——rules.freeRideColor 开着谁都能骑），
// 后 5 个是雷龙系（CommonPetList1 固定配对：布洛多斯、布林帖斯、布拉奇多斯、斯天多斯、邦恩多斯——按人物原形象配对）。
var rideGiftPets = []int{309, 307, 310, 308, 330, 331, 332, 333, 483}

// newbieRideGift 是 ITEM_NewbieRideGift（额外新功能）：老虎与雷龙各挑一只当前角色骑得了的送出
// （mountSprite 试骑乘形象，非 0 就是能骑）。宠物栏不够两个空位时不用掉。
func (w *World) newbieRideGift(e *entity, slot int) {
	free := 0
	for _, p := range e.pets.Pets {
		if p == nil {
			free++
		}
	}
	if free < 2 {
		w.sysMsg(e, "宠物栏的空位不够两个！！", colorYellow)
		return
	}
	var pets []*Pet
	for i, id := range rideGiftPets {
		kind := 0 // 0 老虎、1 雷龙：两类各最多挑一只
		if i >= 4 {
			kind = 1
		}
		if len(pets) > kind { // 这一类已经挑到了
			continue
		}
		en := w.game.Battle.Enemies[id]
		if en == nil {
			continue
		}
		pet := w.petFromEnemy(en)
		if w.mountSprite(e, pet.Sprite) == 0 {
			continue // 这个角色骑不了这只（老虎按发色、雷龙按人物原形象配对）
		}
		pets = append(pets, pet)
	}
	if len(pets) < 2 {
		w.sysMsg(e, "找不到你能骑的老虎或雷。", colorYellow)
		return
	}
	w.addPet(e, pets[0])
	w.addPet(e, pets[1])
	w.sysMsg(e, fmt.Sprintf("拿到%s和%s，可以骑上它们了！", pets[0].Name, pets[1].Name), colorYellow)
	w.useUp(e, slot)
	w.petsChanged(e)
	w.itemsChanged(e)
}

// newbieGiftBoxContents 是新手礼盒（ITEM_NewbieGiftBox，额外新功能）开出的道具：新手套装七件
// （兜 / 铠 / 棍棒 / 盾 / 腰带 / 鞋 / 手套，ITEM_suitEquip 套装：穿齐每回合回 HP100 与恩惠 Lv3）加新手回复药 5 瓶。
var newbieGiftBoxContents = []int{2997, 2994, 2998, 2999, 2995, 2996, 2993, 20628, 20628, 20628, 20628, 20628}

// newbieGiftBox 打开新手礼盒：道具栏要放得下全部内容（装备不堆叠一件一格）才打开，一件不动。
func (w *World) newbieGiftBox(e *entity, slot int) {
	free := 0
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		if e.inv[i] == nil {
			free++
		}
	}
	// 用掉礼盒腾出一格
	need := len(newbieGiftBoxContents) - 1
	if free < need {
		w.sysMsg(e, fmt.Sprintf("道具栏空位不够%d格，请清理后再打开。", need), colorYellow)
		return
	}
	e.inv[slot] = nil
	for _, id := range newbieGiftBoxContents {
		if gd := w.game.Items[id]; gd != nil {
			w.addItem(e.inv, w.newItem(gd))
		}
	}
	w.itemsChanged(e)
	w.sysMsg(e, "打开了新手礼盒，获得新手装备一套与新手回复药×5！", colorYellow)
}

// pointReset 是洗点石（ITEM_PointReset，额外新功能）：等级与转生不变，把已分配到体力 / 腕力 / 耐力 / 敏捷的
// 点数全部收回（加回 c.Points），玩家重新加。转生的基础值也一并收回（转生次数多的收回得多），HP 记 -1 按
// 新点数重算。战斗 / 交易中不用掉。
func (w *World) pointReset(e *entity, slot int) {
	if e.fight != nil {
		w.sysMsg(e, "战斗中不能使用。", colorYellow)
		return
	}
	if e.trade != nil || e.stall != nil || e.buying != nil {
		w.sysMsg(e, "交易中不能使用。", colorYellow)
		return
	}
	c := &e.char
	total := c.Vital + c.Str + c.Tgh + c.Dex
	c.Points += total
	c.Vital, c.Str, c.Tgh, c.Dex = 0, 0, 0, 0
	c.HP = -1 // 满血并按新点数重算（与转生 / 五转石头一致）
	w.sysMsg(e, fmt.Sprintf("洗点成功！收回%d点可分配点数，等级与转生次数不变，请重新加点。", total), colorYellow)
	w.useUp(e, slot)
	w.sendStatus(e)
	w.itemsChanged(e)
}

// useTransReset5 是五转石头（ITEM_TransReset5）：已经 5 转的人用后回到 1 级 0 经验，四项基本状态清 0，
// 可分配点数固定给 175（不清任务旗标、不动转生次数）。不足 5 转时不用掉。
func (w *World) useTransReset5(e *entity, slot int, def *data.ItemDef) {
	const points = 175
	c := &e.char
	if c.Trans < 5 {
		w.sysMsg(e, fmt.Sprintf("只有%d转的人物才能使用%s。", transMax-1, def.Name), colorYellow)
		w.itemsChanged(e)
		return
	}
	if e.fight != nil {
		w.sysMsg(e, "战斗中不能使用。", colorYellow)
		return
	}
	if p := e.pets; p.Ride >= 0 {
		w.dismount(e)
	}
	if e.metamo != nil {
		w.metamo(e, nil, 0)
	}
	c.Level, c.Exp = 1, 0
	c.Vital, c.Str, c.Tgh, c.Dex = 0, 0, 0, 0
	c.Points = points
	c.HP = -1 // 满血（下次取数值时按 1 级算）
	w.sysMsg(e, fmt.Sprintf("%s的力量涌遍全身，你回到了1级，获得%d点可分配点数！", def.Name, points), colorYellow)
	w.useUp(e, slot)
	w.sendStatus(e)
	w.itemsChanged(e)
	w.saveProgress(e)
}

// useOtherEditBase 是 ITEM_useOtherEditBase（灵项链喂宠物）：道具的 MODIFY_ATK / DEF / QUICK / HP 各加到宠物
// CHAR_ALLOCPOINT 的腕 / 耐 / 敏 / 体成长上（每条极品项链 +2）。成长总和最多 150（转宠公式 petTransAns 的
// total1 上限，玛蕾菲雅初始 100，喂满要 25 条）；满了再喂不消耗。用的对象必须是宠物，且 H5 改只有
// 玛蕾菲雅能吃（别的宠物喂了会被转生公式的 total2 叠进去，破坏转生平衡）。
func (w *World) useOtherEditBase(e *entity, slot int, def *data.ItemDef, pet *Pet) {
	if pet == nil {
		w.sysMsg(e, "这条项链要给宠物吃才有用喔。", colorYellow)
		return
	}
	if pet.TempNo != transPetRebel && pet.TempNo != transPetRebl2 { // H5 改：只有玛蕾菲雅能吃灵项链
		w.sysMsg(e, pet.displayName()+"不能吃"+def.Name+"，只有玛蕾菲雅才可以。", colorYellow)
		return
	}
	// 修改值取 min|max|（道具实际效果取两端的较小值；极品项链两栏都是 2）
	const allocMax = 150
	add := [4]int{}
	for i, k := range []int{data.ModHP, data.ModAtk, data.ModDef, data.ModQuick} { // 体 / 腕 / 耐 / 敏（与 Alloc 下标对齐）
		lo, hi := def.Mods[k][0], def.Mods[k][1]
		if lo > hi {
			lo, hi = hi, lo
		}
		v := min(abs(lo), abs(hi))
		if lo < 0 && hi < 0 || lo < 0 {
			v = -v
		}
		add[i] = v
	}
	if add == [4]int{} {
		w.sysMsg(e, "什麽也没有发生。", colorWhite)
		return
	}
	sum := func() int { return pet.Alloc[0] + pet.Alloc[1] + pet.Alloc[2] + pet.Alloc[3] }
	if add[0]+add[1]+add[2]+add[3] > 0 && sum() >= allocMax {
		w.sysMsg(e, pet.displayName()+"的成长已经到顶了（"+fmt.Sprint(allocMax)+"），不用再喂了。", colorYellow)
		return
	}
	// 逐项加，总和超过 150 的部分截掉
	for i := range add {
		if add[i] <= 0 {
			continue
		}
		n := min(add[i], allocMax-sum())
		if n <= 0 {
			break
		}
		pet.Alloc[i] += n
		add[i] = n
	}
	w.sysMsg(e, fmt.Sprintf("%s 吃下%s，成长提升了！（体%d 腕%d 耐%d 敏%d，成长总和 %d/%d）",
		pet.displayName(), def.Name, add[0], add[1], add[2], add[3], sum(), allocMax), colorYellow)
	w.useUp(e, slot)
	w.petsChanged(e)
	w.itemsChanged(e) // 项链吃掉了：道具栏要发给客户端（漏了的话客户端还看到项链）
}
