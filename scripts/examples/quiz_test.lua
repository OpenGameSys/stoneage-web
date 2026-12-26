-- 样板 1：零等待猜题功能自检脚本 (Lua 5.4 严格子集)
-- 入口 A：任意玩家聊天栏输入 /quiz（或 /quiz stats 查看战绩）
-- 入口 B：萨姆吉尔村 (1000, 76, 94) 动态 NPC "猜题考官"

local COLOR_AQUA = 1
local COLOR_YELLOW = 4
local COLOR_GREEN = 5
local COLOR_RED = 6

local QUIZ_NPC_CFG = {
    name = "猜题考官",
    sprite = 16033,
    floor = 1000,
    x = 76,
    y = 94,
    dir = 4,
}

local ITEM_SMALL_MEAT = 1234 -- 小块肉
local ITEM_WISDOM_1X = 24147 -- 一倍智慧之果

-- 题库每行均严格 <= 40 半角字节，且标题行数 + 4 个选项 <= 10 行
local TRIVIA_BANK = {
    {
        title = "第1关: 萨姆吉尔村的村外\n地图楼层编号是以下哪一个?",
        options = { "A. 1000", "B. 2000", "C. 1006", "D. 3000" },
        answer = 1,
    },
    {
        title = "第1关: 石器时代中角色使用\n的基础货币名称叫什么?",
        options = { "A. 金币", "B. 石币", "C. 铜钱", "D. 贝壳" },
        answer = 2,
    },
    {
        title = "第1关: 玩家在游戏中想\n找NPC恢复体力应去哪里?",
        options = { "A. 医院", "B. 杂货店", "C. 武器店", "D. 宠物店" },
        answer = 1,
    },
    {
        title = "第1关: 萨姆吉尔村内用来\n记录复活位置的设施是?",
        options = { "A. 传送门", "B. 储存点", "C. 练功区", "D. 交易所" },
        answer = 2,
    },
}

---@param s string
---@return string
local function trim(s)
    local trimmed = string.gsub(s, "^%s+", "")
    trimmed = string.gsub(trimmed, "%s+$", "")
    return trimmed
end

---@param p Player
---@return integer total
---@return integer best_streak
---@return integer cur_streak
local function read_stats(p)
    local total = tonumber(p:get_data("quiz_total")) or 0
    local best = tonumber(p:get_data("quiz_best_streak")) or 0
    local cur = tonumber(p:get_data("quiz_streak")) or 0
    return total, best, cur
end

---@param p Player
local function reset_streak(p)
    if p:is_online() then
        p:set_data("quiz_streak", "0")
    end
end

---@param p Player
---@param gold integer
---@param bonus_wisdom boolean
local function grant_quiz_reward(p, gold, bonus_wisdom)
    if not p:is_online() then
        return
    end

    p:add_gold(gold)
    local meat_cnt = bonus_wisdom and 2 or 1
    local given_meat = p:give_item(ITEM_SMALL_MEAT, meat_cnt)
    local given_fruit = 0
    if bonus_wisdom then
        given_fruit = p:give_item(ITEM_WISDOM_1X, 1)
    end

    local total, best, cur = read_stats(p)
    total = total + 1
    cur = cur + 1
    if cur > best then
        best = cur
    end
    p:set_data("quiz_total", tostring(total))
    p:set_data("quiz_streak", tostring(cur))
    p:set_data("quiz_best_streak", tostring(best))

    local msg = string.format(
        "猜题通关! 获得 %d 石币、小块肉x%d",
        gold, given_meat
    )
    if given_fruit > 0 then
        msg = msg .. string.format("、一倍智慧之果x%d", given_fruit)
    end
    msg = msg .. string.format(" | 累计答对: %d, 最高连胜: %d", total, best)
    p:sys_msg(msg, COLOR_GREEN)

    local alert_msg = string.format(
        "恭喜通关!\n石币 +%d, 小块肉 +%d\n累计答对: %d (最高连胜: %d)",
        gold, given_meat, total, best
    )
    if given_fruit > 0 then
        alert_msg = string.format(
            "翻倍挑战成功!\n石币 +%d, 小块肉 +%d, 智慧之果 +%d\n累计答对: %d (最高连胜: %d)",
            gold, given_meat, given_fruit, total, best
        )
    end
    p:alert(alert_msg)
end

---@param p Player
local function run_stage3(p)
    if not p:is_online() then
        return
    end
    local confirm_text = "前两关全对! 基础奖励:\n500 石币 + 小块肉 x1\n是否挑战翻倍附加题?\n(选'否'立即稳拿基础奖励)"
    p:confirm(confirm_text, function(yes)
        if not p:is_online() then
            return
        end
        if not yes then
            grant_quiz_reward(p, 500, false)
            return
        end

        local ba = math.random(11, 19)
        local bb = math.random(3, 8)
        local bc = math.random(5, 15)
        local bans = ba * bb - bc
        local prompt = string.format(
            "第3关 翻倍附加题:\n请计算 %d * %d - %d = ?\n(答对双倍奖励，答错奖励归零)",
            ba, bb, bc
        )
        p:input(prompt, function(text)
            if not p:is_online() then
                return
            end
            if text == nil then
                p:sys_msg("你放弃了翻倍附加题，挑战结束。", COLOR_YELLOW)
                return
            end
            local cleaned = trim(text)
            if string.match(cleaned, "^%-?%d+$") and tonumber(cleaned) == bans then
                grant_quiz_reward(p, 1000, true)
            else
                reset_streak(p)
                p:sys_msg(string.format("翻倍附加题答错! 正确答案是 %d。", bans), COLOR_RED)
                p:alert(string.format("翻倍挑战失败!\n正确答案是: %d\n下次稳扎稳打吧~", bans))
            end
        end)
    end)
end

---@param p Player
local function run_stage2(p)
    if not p:is_online() then
        return
    end
    local a = math.random(3, 12)
    local b = math.random(2, 9)
    local c = math.random(1, 20)
    local ans = a * b + c
    local prompt = string.format(
        "第2关 (实时心算验证):\n请计算 %d * %d + %d = ?\n(请输入整数答案)",
        a, b, c
    )
    p:input(prompt, function(text)
        if not p:is_online() then
            return
        end
        if text == nil then
            p:sys_msg("你取消了猜题挑战。", COLOR_YELLOW)
            return
        end
        local cleaned = trim(text)
        if string.match(cleaned, "^%-?%d+$") and tonumber(cleaned) == ans then
            run_stage3(p)
        else
            reset_streak(p)
            p:sys_msg(string.format("第2关回答错误! 正确答案是 %d。", ans), COLOR_RED)
            p:alert(string.format("回答错误!\n%d * %d + %d = %d\n欢迎随时重新挑战!", a, b, c, ans))
        end
    end)
end

---@param p Player
local function start_quiz(p)
    if not p:is_online() then
        return
    end
    if p:in_battle() then
        p:sys_msg("战斗中无法进行猜题，请战斗结束后再试。", COLOR_RED)
        return
    end

    local q = TRIVIA_BANK[math.random(1, #TRIVIA_BANK)]
    p:select(q.title, q.options, function(index, _label)
        if not p:is_online() then
            return
        end
        if index == nil then
            p:sys_msg("你取消了猜题挑战。", COLOR_YELLOW)
            return
        end
        if index == q.answer then
            run_stage2(p)
        else
            reset_streak(p)
            local correct_label = q.options[q.answer] or tostring(q.answer)
            p:sys_msg("第1关回答错误! 正确答案: " .. correct_label, COLOR_RED)
            p:alert("第1关回答错误!\n正确答案是:\n" .. correct_label)
        end
    end)
end

---@param p Player
local function show_stats(p)
    local total, best, cur = read_stats(p)
    p:sys_msg(string.format(
        "[猜题战绩] 累计答对: %d 轮 | 当前连胜: %d | 最高连胜: %d",
        total, cur, best
    ), COLOR_AQUA)
end

local quiz_npc = sa.world.spawn_npc(QUIZ_NPC_CFG)
quiz_npc:on_talk(function(p)
    quiz_npc:say("想测试 Lua 猜题三连闯关吗？随时找我！")
    start_quiz(p)
end)

sa.on_command("quiz", { desc = "零等待猜题自检 (/quiz stats 查看战绩)", gm_only = false }, function(p, args)
    local sub = string.lower(trim(args))
    if sub == "stats" then
        show_stats(p)
        return
    end
    start_quiz(p)
end)
