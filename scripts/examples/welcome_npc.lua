-- 样板 2：萨姆吉尔村活动使者 (Lua 5.4 严格子集)
-- 位置：萨姆吉尔村储存点旁 (floor 1000, 92, 98)
-- 功能：每日签到领补给、口令兑换欢迎宠、状态快速恢复、查看个人活动记录

local COLOR_AQUA = 1
local COLOR_YELLOW = 4
local COLOR_GREEN = 5
local COLOR_RED = 6

local WELCOME_NPC_CFG = {
    name = "活动使者",
    sprite = 16017,
    floor = 1000,
    x = 92,
    y = 98,
    dir = 4,
}

local ITEM_SMALL_MEAT = 1234 -- 小块肉
local ITEM_HP_POTION = 1500  -- 耐久力回复药(100)
local ITEM_MP_POTION = 1510  -- 气力回复药(20)
local PET_BLACK_URI = 475    -- 黑乌力

---@param s string
---@return string
local function trim(s)
    local trimmed = string.gsub(s, "^%s+", "")
    trimmed = string.gsub(trimmed, "%s+$", "")
    return trimmed
end

--- 返回当前东八区日期序号（禁用 os 库时的安全替代计算）
---@return integer
local function current_day_index()
    return math.floor((sa.now() + 8 * 3600) / 86400)
end

---@param p Player
local function handle_checkin(p)
    if not p:is_online() then
        return
    end
    local today = tostring(current_day_index())
    if p:get_data("checkin_day") == today then
        p:sys_msg("你今天已经完成过每日签到了，请明天再来！", COLOR_YELLOW)
        p:alert("你今天已经签到过了！\n请明天再来领取每日补给。")
        return
    end

    p:set_data("checkin_day", today)
    local count = (tonumber(p:get_data("checkin_count")) or 0) + 1
    p:set_data("checkin_count", tostring(count))

    p:add_gold(2000)
    local hp_given = p:give_item(ITEM_HP_POTION, 1) or 0
    local mp_given = p:give_item(ITEM_MP_POTION, 1) or 0

    p:sys_msg(string.format(
        "每日签到成功! 获得 2000 石币、回复药x%d、气力药x%d (累计签到 %d 天)",
        hp_given, mp_given, count
    ), COLOR_GREEN)
    local supply_note = (hp_given + mp_given > 0) and " + 补给药水" or "（背包已满，补给未发放）"
    p:alert(string.format(
        "每日签到成功!\n获得 2000 石币%s\n累计签到天数: %d 天",
        supply_note, count
    ))
end

---@param p Player
local function handle_promo_code(p)
    if not p:is_online() then
        return
    end
    if p:get_data("redeemed_welcome") == "1" then
        p:sys_msg("每个角色只能兑换一次新人欢迎口令礼包。", COLOR_YELLOW)
        p:alert("你已经领取过新人欢迎口令礼包啦，\n每个角色限领一次。")
        return
    end

    p:input("请输入活动兑换口令:\n(提示: 可输入 SA2026 或 WELCOME)", function(text)
        if not p:is_online() then
            return
        end
        if text == nil then
            return
        end
        local code = string.upper(trim(text))
        if code ~= "SA2026" and code ~= "WELCOME" then
            p:sys_msg("口令无效，请输入正确的活动口令（如 SA2026）。", COLOR_RED)
            p:alert("口令无效！\n请确认口令拼写（例如: SA2026）。")
            return
        end

        if p:get_data("redeemed_welcome") == "1" then
            p:alert("你已经领取过该口令礼包了。")
            return
        end

        if not p:give_pet(PET_BLACK_URI, 1) then
            p:sys_msg("宠物栏已满，无法领取活动宠物，请先清理空位！", COLOR_RED)
            p:alert("宠物栏已满！\n请先腾出一个宠物空位后再来兑换。")
            return
        end

        p:set_data("redeemed_welcome", "1")
        local meat_given = p:give_item(ITEM_SMALL_MEAT, 2)
        p:sys_msg(string.format(
            "口令兑换成功! 获得宠物【黑乌力 Lv.1】与小块肉x%d！",
            meat_given
        ), COLOR_GREEN)
        p:alert(string.format(
            "口令兑换成功!\n已发放宠物【黑乌力 Lv.1】\n并附赠小块肉 x%d!",
            meat_given
        ))
    end)
end

---@param p Player
local function handle_quick_heal(p)
    if not p:is_online() then
        return
    end
    if p:in_battle() then
        p:sys_msg("战斗中无法进行快速恢复。", COLOR_RED)
        return
    end
    p:heal()
    p:sys_msg("活动使者为你和宠物恢复了全部体力与气力！", COLOR_AQUA)
    p:alert("恢复完成!\n人物与出战/骑乘宠物状态已回满。")
end

---@param p Player
local function handle_show_record(p)
    if not p:is_online() then
        return
    end
    local today = tostring(current_day_index())
    local signed_today = (p:get_data("checkin_day") == today) and "已签到" or "未签到"
    local checkin_cnt = tonumber(p:get_data("checkin_count")) or 0
    local welcome_got = (p:get_data("redeemed_welcome") == "1") and "已领取" or "未领取"
    local quiz_total = tonumber(p:get_data("quiz_total")) or 0
    local siege_score = tonumber(p:get_data("siege_score")) or 0

    p:alert(string.format(
        "个人活动记录:\n今日签到: %s (累计 %d 天)\n新人礼券: %s\n猜题通关: %d 次 | 攻城积分: %d",
        signed_today, checkin_cnt, welcome_got, quiz_total, siege_score
    ))
end

local welcome_npc = sa.world.spawn_npc(WELCOME_NPC_CFG)

welcome_npc:on_talk(function(p)
    if not p:is_online() then
        return
    end
    welcome_npc:say("欢迎来到萨姆吉尔村！记得每日签到和兑换福利哦~")
    local title = "活动使者为您服务:\n请选择要办理的活动项目:"
    local options = {
        "1. 每日签到领补给",
        "2. 输入口令领福利宠",
        "3. 状态快速全恢复",
        "4. 查看个人活动记录",
    }
    p:select(title, options, function(index, _label)
        if not p:is_online() or index == nil then
            return
        end
        if index == 1 then
            handle_checkin(p)
        elseif index == 2 then
            handle_promo_code(p)
        elseif index == 3 then
            handle_quick_heal(p)
        elseif index == 4 then
            handle_show_record(p)
        end
    end)
end)
