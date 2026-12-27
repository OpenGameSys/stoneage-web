-- 样板 3：萨姆吉尔村怪物攻城活动 (Lua 5.4 严格子集)
-- 命令（仅 GM）：
--   /lua siege start       10 秒广播预告后刷出第 1 波
--   /lua siege start now   跳过预告 0 秒立即刷出第 1 波
--   /lua siege stop        立即中止攻城并清场
--   /lua siege status      查看当前波次与剩余怪物数

local COLOR_AQUA = 1
local COLOR_YELLOW = 4
local COLOR_GREEN = 5
local COLOR_RED = 6

local SIEGE_FLOOR = 1000
local COUNTDOWN_MS = 10000
local TIMEOUT_MS = 15 * 60 * 1000
local TAUNT_MS = 30000
local PATROL_MS = 900
local ROAM_RADIUS = 5
local BOSS_ROAM_RADIUS = 3

local ITEM_WISDOM_2X = 24148 -- 双倍智慧之果
local PET_RED_DRAGON = 352 -- 巴朵兰恩（红暴）

-- 萨姆吉尔村中央开阔广场刷怪锚点（远离建筑占地、围栏窄缝、传送点与固定活动 NPC）
local SPAWN_POINTS = {
    { x = 78, y = 88, dir = 4 },
    { x = 84, y = 88, dir = 6 },
    { x = 81, y = 92, dir = 0 },
    { x = 74, y = 88, dir = 4 },
    { x = 88, y = 90, dir = 6 },
    { x = 72, y = 91, dir = 2 },
    { x = 85, y = 94, dir = 0 },
    { x = 90, y = 86, dir = 6 },
}

local WAVES = {
    {
        title = "第 1 波（先锋斥候群）",
        monsters = {
            {
                name = "攻城乌力",
                sprite = 100250,
                gold = 300,
                exp = 500,
                score = 10,
                enemies = { { id = 9, level = 15 }, { id = 9, level = 15 } },
            },
            {
                name = "狂暴威威",
                sprite = 100264,
                gold = 350,
                exp = 600,
                score = 10,
                enemies = { { id = 29, level = 18 }, { id = 29, level = 18 } },
            },
            {
                name = "突袭凯比",
                sprite = 100296,
                gold = 400,
                exp = 700,
                score = 10,
                enemies = { { id = 63, level = 20 }, { id = 63, level = 20 } },
            },
            {
                name = "侦察乌力队",
                sprite = 100250,
                gold = 350,
                exp = 600,
                score = 10,
                enemies = { { id = 9, level = 16 }, { id = 29, level = 16 } },
            },
        },
    },
    {
        title = "第 2 波（人龙精英队）",
        monsters = {
            {
                name = "精英加格",
                sprite = 100341,
                gold = 1000,
                exp = 1800,
                score = 25,
                enemies = { { id = 321, level = 45 }, { id = 321, level = 45 } },
            },
            {
                name = "蓝人龙队长",
                sprite = 100288,
                gold = 1200,
                exp = 2200,
                score = 30,
                enemies = { { id = 55, level = 55 }, { id = 321, level = 45 } },
            },
            {
                name = "黄人龙队长",
                sprite = 100289,
                gold = 1200,
                exp = 2200,
                score = 30,
                enemies = { { id = 56, level = 55 }, { id = 321, level = 45 } },
            },
        },
    },
    {
        title = "第 3 波（暴龙王降临）",
        monsters = {
            {
                name = "暴龙王·巴朵兰恩",
                sprite = 100373,
                is_boss = true,
                gold = 5000,
                exp = 10000,
                score = 100,
                enemies = { { id = 352, level = 85 }, { id = 55, level = 70 }, { id = 56, level = 70 } },
            },
            {
                name = "护卫·贝鲁卡",
                sprite = 100327,
                gold = 2000,
                exp = 4000,
                score = 40,
                enemies = { { id = 307, level = 75 }, { id = 55, level = 65 } },
            },
            {
                name = "先锋·帖拉所伊朵",
                sprite = 100374,
                gold = 2200,
                exp = 4500,
                score = 45,
                enemies = { { id = 353, level = 78 }, { id = 56, level = 65 } },
            },
        },
    },
}

local TAUNT_LINES = {
    "萨姆吉尔村的粮食归我们了！",
    "有胆量的勇士就上来一战吧！",
    "这片广场很快就会变成我们的领地！",
}

local state = {
    phase = "idle", ---@type "idle"|"countdown"|"active"
    run_id = 0,
    wave = 0,
    remaining = 0,
    started_at = 0,
    monsters = {}, ---@type table<integer, { npc: Npc, spec: table, busy: boolean, roam_radius: integer }>
    countdown_timer = nil, ---@type integer?
    timeout_timer = nil, ---@type integer?
    taunt_timer = nil, ---@type integer?
    patrol_timer = nil, ---@type integer?
}

local function cancel_all_timers()
    if state.countdown_timer ~= nil then
        sa.cancel_timer(state.countdown_timer)
        state.countdown_timer = nil
    end
    if state.timeout_timer ~= nil then
        sa.cancel_timer(state.timeout_timer)
        state.timeout_timer = nil
    end
    if state.taunt_timer ~= nil then
        sa.cancel_timer(state.taunt_timer)
        state.taunt_timer = nil
    end
    if state.patrol_timer ~= nil then
        sa.cancel_timer(state.patrol_timer)
        state.patrol_timer = nil
    end
end

local function despawn_all_monsters()
    for npc_id, entry in pairs(state.monsters) do
        if entry.npc and entry.npc:is_valid() then
            entry.npc:despawn()
        end
        state.monsters[npc_id] = nil
    end
    state.remaining = 0
end

---@param announce_text? string
---@param announce_color? integer
local function reset_siege(announce_text, announce_color)
    cancel_all_timers()
    despawn_all_monsters()
    state.phase = "idle"
    state.wave = 0
    state.started_at = 0
    if announce_text and announce_text ~= "" then
        sa.world.announce(announce_text, announce_color or COLOR_YELLOW)
    end
end

---@param p Player
---@param survivors Player[]
---@param spec table
local function reward_winners(p, survivors, spec)
    local list = survivors
    if list == nil or #list == 0 then
        list = { p }
    end

    for _, member in ipairs(list) do
        if member and member:is_online() then
            member:add_gold(spec.gold)
            member:add_exp(spec.exp)
            local prev_score = tonumber(member:get_data("siege_score")) or 0
            local new_score = prev_score + spec.score
            member:set_data("siege_score", tostring(new_score))

            local msg = string.format(
                "击破【%s】! 获得 %d 石币、%d 经验、攻城积分 +%d (总积分: %d)",
                spec.name, spec.gold, spec.exp, spec.score, new_score
            )
            if spec.is_boss then
                local fruit = member:give_item(ITEM_WISDOM_2X, 1)
                local pet_ok = member:give_pet(PET_RED_DRAGON, 1)
                if fruit > 0 then
                    msg = msg .. string.format("、双倍智慧之果x%d", fruit)
                end
                if pet_ok then
                    msg = msg .. "、战利宠【巴朵兰恩 Lv.1】"
                else
                    member:add_gold(2000)
                    msg = msg .. "（宠物栏满折现 +2000 石币）"
                end
            end
            member:sys_msg(msg, COLOR_GREEN)
        end
    end
end

local spawn_wave ---@type fun(wave_idx: integer)

---@param npc Npc
---@param spec table
---@param my_run_id integer
local function bind_monster_talk(npc, spec, my_run_id)
    local npc_id = npc:id()
    npc:on_talk(function(p)
        if not p:is_online() then
            return
        end
        if state.run_id ~= my_run_id or state.phase ~= "active" then
            return
        end
        local entry = state.monsters[npc_id]
        if entry == nil or not npc:is_valid() then
            return
        end
        if entry.busy or npc:in_battle() then
            p:sys_msg("该攻城怪物正在与其他勇士战斗中，请稍候或选择其他目标！", COLOR_YELLOW)
            return
        end
        if p:in_battle() then
            p:sys_msg("你当前正在战斗中。", COLOR_RED)
            return
        end

        entry.busy = true

        local ok, err = p:start_battle({ enemies = spec.enemies, npc = npc }, function(result, survivors)
            if state.run_id ~= my_run_id or state.phase ~= "active" then
                return
            end
            local cur = state.monsters[npc_id]
            if cur == nil then
                return
            end

            if result ~= "win" then
                cur.busy = false
                if npc:is_valid() then
                    npc:say("哼，不自量力的家伙！")
                end
                return
            end

            state.monsters[npc_id] = nil
            state.remaining = math.max(0, state.remaining - 1)
            if npc:is_valid() then
                npc:despawn()
            end

            local killer_name = p:name()
            if not killer_name and survivors and survivors[1] then
                killer_name = survivors[1]:name()
            end
            killer_name = killer_name or "勇士"
            reward_winners(p, survivors, spec)

            if spec.is_boss then
                sa.world.announce(
                    string.format("【怪物攻城】勇士 %s 率队斩杀了首领【%s】！", killer_name, spec.name),
                    COLOR_GREEN
                )
            end

            if state.remaining == 0 then
                if state.wave < #WAVES then
                    sa.world.announce(
                        string.format("【怪物攻城】第 %d 波怪物已肃清！下一波即将来袭！", state.wave),
                        COLOR_AQUA
                    )
                    spawn_wave(state.wave + 1)
                else
                    reset_siege("【怪物攻城】萨姆吉尔村守卫胜利！全部入侵怪物已被彻底肃清！", COLOR_GREEN)
                end
            end
        end)

        if not ok then
            entry.busy = false
            p:sys_msg("无法发起战斗：" .. tostring(err or "当前忙碌"), COLOR_RED)
            return
        end
        npc:say("竟敢主动迎战！看招！")
    end)
end

spawn_wave = function(wave_idx)
    local wave_def = WAVES[wave_idx]
    if wave_def == nil then
        reset_siege("【怪物攻城】活动结束。", COLOR_YELLOW)
        return
    end

    despawn_all_monsters()
    state.wave = wave_idx
    state.remaining = 0
    local my_run_id = state.run_id

    for idx, spec in ipairs(wave_def.monsters) do
        local pt = SPAWN_POINTS[((idx - 1) % #SPAWN_POINTS) + 1]
        local sx, sy = sa.world.find_free_tile(SIEGE_FLOOR, pt.x, pt.y, 4)
        if sx == nil or sy == nil then
            sx, sy = pt.x, pt.y
        end

        local npc = sa.world.spawn_npc({
            name = spec.name,
            sprite = spec.sprite,
            floor = SIEGE_FLOOR,
            x = sx,
            y = sy,
            dir = pt.dir,
        })
        local radius = spec.is_boss and BOSS_ROAM_RADIUS or ROAM_RADIUS
        state.monsters[npc:id()] = { npc = npc, spec = spec, busy = false, roam_radius = radius }
        state.remaining = state.remaining + 1
        bind_monster_talk(npc, spec, my_run_id)
        npc:say(spec.is_boss and "本王亲临萨姆吉尔村，谁来受死！" or "冲啊！占领萨姆吉尔村！")
    end

    sa.world.announce(
        string.format(
            "【怪物攻城】%s 已在萨姆吉尔村广场（1000）集结！共 %d 只怪物，请勇士们速去迎战！",
            wave_def.title, state.remaining
        ),
        COLOR_YELLOW
    )
end

---@param immediate boolean
---@param initiator Player
local function start_siege(immediate, initiator)
    if state.phase ~= "idle" then
        initiator:sys_msg("怪物攻城已经在进行中！输入 /lua siege status 查看当前进度。", COLOR_RED)
        return
    end

    state.run_id = state.run_id + 1
    local my_run_id = state.run_id
    state.started_at = sa.now()

    state.timeout_timer = sa.after(TIMEOUT_MS, function()
        if state.run_id == my_run_id and state.phase ~= "idle" then
            reset_siege("【怪物攻城】攻城时间已到，残余怪物已撤退清场！", COLOR_YELLOW)
        end
    end)

    state.taunt_timer = sa.every(TAUNT_MS, function()
        if state.run_id ~= my_run_id or state.phase ~= "active" then
            return
        end
        for _, entry in pairs(state.monsters) do
            if not entry.busy and entry.npc:is_valid() then
                entry.npc:say(TAUNT_LINES[math.random(1, #TAUNT_LINES)])
                break
            end
        end
    end)

    -- 错峰自然巡逻：每只空闲怪物独立随机迈步、转头张望或驻足，由底层四重碰撞检测防穿墙/防切屋角/防重叠
    state.patrol_timer = sa.every(PATROL_MS, function()
        if state.run_id ~= my_run_id or state.phase ~= "active" then
            return
        end
        for _, entry in pairs(state.monsters) do
            if not entry.busy and entry.npc:is_valid() and not entry.npc:in_battle() then
                local roll = math.random(1, 100)
                if roll <= 65 then
                    entry.npc:roam(entry.roam_radius)
                elseif roll <= 80 then
                    entry.npc:turn(math.random(0, 7))
                end
            end
        end
    end)

    if immediate then
        state.phase = "active"
        spawn_wave(1)
        return
    end

    state.phase = "countdown"
    sa.world.announce(
        "【怪物攻城预告】侦察兵发现大批怪物正在逼近萨姆吉尔村（1000），10 秒后展开进攻！",
        COLOR_YELLOW
    )
    state.countdown_timer = sa.after(COUNTDOWN_MS, function()
        state.countdown_timer = nil
        if state.run_id ~= my_run_id or state.phase ~= "countdown" then
            return
        end
        state.phase = "active"
        spawn_wave(1)
    end)
end

---@param p Player
local function report_status(p)
    if state.phase == "idle" then
        p:sys_msg("[怪物攻城] 当前状态: 空闲（未开启）。GM 可使用 /lua siege start now 立即开启。", COLOR_AQUA)
        return
    end
    local elapsed = math.max(0, sa.now() - state.started_at)
    if state.phase == "countdown" then
        p:sys_msg(string.format("[怪物攻城] 状态: 倒计时预告中（已用时 %d 秒）", elapsed), COLOR_AQUA)
        return
    end
    p:sys_msg(string.format(
        "[怪物攻城] 状态: 进行中 | 当前波次: %d/%d | 剩余怪物: %d | 已用时: %d 秒",
        state.wave, #WAVES, state.remaining, elapsed
    ), COLOR_AQUA)
end

sa.on_command("siege", { desc = "怪物攻城管理 (start / start now / stop / status)", gm_only = true }, function(p, args)
    local tokens = {}
    for tok in string.gmatch(args, "%S+") do
        tokens[#tokens + 1] = string.lower(tok)
    end
    local cmd = tokens[1]
    local arg2 = tokens[2]
    if cmd == nil or (cmd == "status" and arg2 == nil) then
        report_status(p)
    elseif cmd == "start" and arg2 == nil then
        start_siege(false, p)
    elseif cmd == "start" and arg2 == "now" and tokens[3] == nil then
        start_siege(true, p)
    elseif cmd == "stop" and arg2 == nil then
        if state.phase == "idle" then
            p:sys_msg("当前没有进行中的怪物攻城。", COLOR_YELLOW)
            return
        end
        reset_siege("【怪物攻城】活动已被 GM 手动中止，攻城怪物已全部撤离。", COLOR_YELLOW)
    else
        p:sys_msg("用法: /lua siege <start | start now | stop | status>", COLOR_YELLOW)
    end
end)

sa.on_unload(function()
    cancel_all_timers()
    state.phase = "idle"
    state.monsters = {}
    state.remaining = 0
end)
