---@meta
--- StoneAge GoLua Scripting API Type Definitions (Lua 5.4 / LuaLS)
--- 石器时代 GoLua 脚本引擎类型声明与悬停文档（不参与运行时加载）

--- 聊天与系统提示色号（对应客户端 FONT_PAL）
--- Chat / system message color palette indices:
--- 0=白色(White), 1=青色(Aqua), 2=紫色(Purple), 3=蓝色(Blue), 4=黄色(Yellow),
--- 5=绿色(Green), 6=红色(Red), 7=灰色(Gray), 8=浅蓝(Blue2), 9=浅绿(Green2)
---@alias ColorCode 0|1|2|3|4|5|6|7|8|9|integer

---@alias BattleResult "win"|"lose"|"escape"

---@alias EventName "login"|"logout"|"battle_end"|"level_up"

--- 动态 NPC 创建选项 / Options for `sa.world.spawn_npc`
---@class SpawnNpcOpts
---@field name string NPC 名称 / Display name
---@field sprite integer NPC 外观编号（见 gamedata/npc）/ Sprite ID
---@field floor integer 地图楼层 ID（如萨姆吉尔村为 1000）/ Map floor ID
---@field x integer X 坐标 / X coordinate
---@field y integer Y 坐标 / Y coordinate
---@field dir? integer 朝向 0..7（默认 0）/ Facing direction 0..7 (default 0)

--- 战斗敌人定义 / Enemy entry in `BattleOpts.enemies`
---@class EnemySpec
---@field id integer 敌人 ID（见 gamedata/battle/enemy1.txt）/ Enemy ID
---@field level? integer 敌人等级（<=0 或省略时使用 LvMin）/ Optional enemy level

--- 发起自定义战斗选项 / Options for `Player:start_battle`
---@class BattleOpts
---@field enemies EnemySpec[] 敌人列表（1..10 个）/ Enemy list (1..10 entries)
---@field npc? Npc 关联动态 NPC（用于占线互斥与头顶战斗标识）/ Optional attached Npc handle

--- 斜杠命令注册选项 / Options for `sa.on_command`
---@class CommandOpts
---@field desc? string 命令说明（显示在帮助与 GM 面板）/ Command description
---@field gm_only? boolean 是否仅限 GM 使用（默认 true）/ Restrict to GM accounts (default true)

--- 文本输入弹窗选项 / Options for `Player:input`
---@class InputOpts
---@field wide? boolean 是否使用宽输入窗（默认 false）/ Use wide input dialog (default false)

--- 动态 NPC 安全句柄（绑定当前脚本代际，重载或销毁后自动失效）
--- Managed dynamic NPC handle (scoped to VM generation).
---@class Npc
local Npc = {}

--- 返回动态 NPC 的唯一 ID（>= 3000000）；句柄失效时返回 `nil, "stale npc handle"`。
--- Return the dynamic NPC's runtime ID (>= 3,000,000), or `nil, "stale npc handle"` when stale.
---@return integer? id
---@return string? err
function Npc:id() end

--- 检查该 NPC 句柄是否仍然有效（未销毁且未被热重载替换）。
--- Check whether this NPC handle is still valid in the current VM generation.
---@return boolean
function Npc:is_valid() end

--- 获取 NPC 当前坐标：`floor, x, y, dir`；句柄失效时返回 `nil`。
--- Get NPC position (`floor, x, y, dir`), or `nil` if stale.
---@return integer? floor
---@return integer? x
---@return integer? y
---@return integer? dir
function Npc:pos() end

--- 让 NPC 在附近频道发言并冒出头顶气泡（仅视野内玩家可见）。
--- Make the NPC speak in nearby chat and show a speech bubble to visible players.
---@param text string 发言内容 / Speech text
function Npc:say(text) end

--- 移动或传送 NPC 到指定楼层与坐标。
--- Move or warp the NPC to the specified floor and coordinates.
---@param floor integer 目标楼层 / Target floor ID
---@param x integer 目标 X / Target X
---@param y integer 目标 Y / Target Y
---@param dir? integer 朝向 0..7（默认 0）/ Optional facing direction (default 0)
---@return boolean? ok 移动成功返回 true；位置非法返回 false；句柄失效返回 nil / True on success, false if invalid, nil if stale
---@return string? err 句柄失效时返回 `"stale npc handle"` / Error message when stale
function Npc:move(floor, x, y, dir) end

--- 朝指定方向 `dir`（0..7）平滑迈出 1 格（播放客户端走路动画）。
--- 自动校验地形阻挡、多格建筑占地、斜走切屋角、传送点门口缓冲、实体互斥及战斗/对话忙碌状态。
--- Walk 1 adjacent tile in `dir` (0..7) with full obstacle, building-footprint, corner-cutting, warp, and occupancy checks.
---@param dir integer 方向 0..7 / Direction 0..7
---@return boolean? ok 迈步成功返回 true；受阻或忙碌返回 false；句柄失效返回 nil / True if stepped, false if blocked/busy, nil if stale
---@return string? err 句柄失效时返回 `"stale npc handle"` / Error message when stale
function Npc:step(dir) end

--- 原地转向 `dir`（0..7）并向视野内玩家广播转向包。
--- Rotate in place to `dir` (0..7) and broadcast `ObjTurn` to nearby players.
---@param dir integer 方向 0..7 / Direction 0..7
---@return boolean? ok 成功返回 true；忙碌或方向非法返回 false；句柄失效返回 nil / True on success, false if busy/invalid, nil if stale
---@return string? err 句柄失效时返回 `"stale npc handle"` / Error message when stale
function Npc:turn(dir) end

--- 在出生锚点（或显式指定的 `anchor_x, anchor_y`）半径 `radius` 内自然巡逻迈出 1 步。
--- 内置四重障碍防护（地块通行、多格房屋占地、斜向防切屋角、传送点与实体避让），战斗或弹窗对话中自动停步。
--- Take 1 collision-safe patrol step within Chebyshev `radius` (default 4) of its spawn anchor (or `anchor_x, anchor_y`).
---@param radius? integer 巡逻半径（默认 4）/ Patrol radius (default 4)
---@param anchor_x? integer 可选锚点 X（默认出生点 X）/ Optional anchor X (defaults to spawn X)
---@param anchor_y? integer 可选锚点 Y（默认出生点 Y）/ Optional anchor Y (defaults to spawn Y)
---@return boolean? ok 迈步成功返回 true；受阻或忙碌返回 false；句柄失效返回 nil / True if stepped, false if blocked/busy, nil if stale
---@return string? err 句柄失效时返回 `"stale npc handle"` / Error message when stale
function Npc:roam(radius, anchor_x, anchor_y) end

--- 销毁该动态 NPC 并清理其挂起弹窗回调。
--- Despawn this dynamic NPC and cancel its pending window callbacks.
function Npc:despawn() end

--- 检查该 NPC 当前是否正在被玩家战斗占用。
--- Return whether this NPC is currently engaged in a battle.
---@return boolean
function Npc:in_battle() end

--- 注册玩家点击与该 NPC 对话时的回调。
--- Register a callback invoked when a player talks to this NPC.
---@param fn fun(player: Player) 对话回调 / Talk callback
function Npc:on_talk(fn) end

--- 玩家角色安全句柄（操作前自动检查角色是否在线）
--- Managed player handle (methods safely no-op / return nil when offline).
---@class Player
local Player = {}

--- 检查玩家当前是否仍在线。
--- Check whether the player is currently online.
---@return boolean
function Player:is_online() end

--- 返回角色数据库 ID（`CharID`）；离线时返回 `nil`。
--- Return the character's persistent database ID, or `nil` if offline.
---@return integer?
function Player:id() end

--- 返回角色名称；离线时返回 `nil`。
--- Return the character name, or `nil` if offline.
---@return string?
function Player:name() end

--- 返回所属账号名；离线时返回 `nil`。
--- Return the account name, or `nil` if offline.
---@return string?
function Player:account() end

--- 返回该角色是否拥有 GM 权限。
--- Return whether the player has GM privileges.
---@return boolean
function Player:is_gm() end

--- 返回当前等级；离线时返回 `nil`。
--- Return current character level, or `nil` if offline.
---@return integer?
function Player:level() end

--- 返回当前转生次数（0..6）；离线时返回 `nil`。
--- Return current transmigration count, or `nil` if offline.
---@return integer?
function Player:trans() end

--- 返回身上石币数量；离线时返回 `nil`。
--- Return current gold amount, or `nil` if offline.
---@return integer?
function Player:gold() end

--- 返回当前显示声望值（已按原版 /100 折算）；离线时返回 `nil`。
--- Return displayed fame points, or `nil` if offline.
---@return integer?
function Player:fame() end

--- 获取玩家当前位置：`floor, x, y, dir`；离线时返回 `nil`。
--- Get player position (`floor, x, y, dir`), or `nil` if offline.
---@return integer? floor
---@return integer? x
---@return integer? y
---@return integer? dir
function Player:pos() end

--- 检查玩家当前是否处于战斗中。
--- Check whether the player is currently in battle.
---@return boolean
function Player:in_battle() end

--- 向该玩家发送系统文字消息（默认黄色 4）。
--- Send a system chat message to the player (default yellow = 4).
---@param text string 消息文本 / Message text
---@param color? ColorCode 颜色编号（默认 4 黄色）/ Color code (default 4)
function Player:sys_msg(text, color) end

--- 将玩家传送到指定楼层与坐标。
--- Warp the player to the target floor and coordinates.
---@param floor integer 目标楼层 ID / Target floor ID
---@param x integer 目标 X / Target X
---@param y integer 目标 Y / Target Y
---@param dir? integer 朝向 0..7 / Optional facing direction
---@return boolean ok
function Player:warp(floor, x, y, dir) end

--- 恢复玩家及出战/骑乘宠物的体力、气力与异常状态。
--- Fully heal the player and active pets.
---@return boolean ok
function Player:heal() end

--- 增减玩家石币（负数扣除，扣除不足时返回 false 且不变更；增加超过上限时封顶）。
--- Add or deduct player gold (deduction fails if insufficient; addition caps at maxGold).
---@param delta integer 石币变化量（可正可负）/ Gold delta
---@return boolean ok
function Player:add_gold(delta) end

--- 给予玩家经验值，返回本次实际提升的等级数；离线时返回 `nil`。
--- Grant experience points to the player and return levels gained, or `nil` if offline.
---@param amount integer 经验值（需 > 0）/ Experience points (> 0)
---@return integer? levels_gained
function Player:add_exp(amount) end

--- 增减玩家显示声望点数（内部自动按 x100 换算）。
--- Add or deduct displayed fame points.
---@param delta integer 声望变化点数 / Fame delta in displayed points
---@return boolean ok
function Player:add_fame(delta) end

--- 发放指定道具到背包，返回实际成功放入的数量（背包满可能少于 count）；离线时返回 `nil`。
--- Give items to the player's inventory and return actual count given, or `nil` if offline.
---@param item_id integer 道具 ID（见 gamedata/item）/ Item ID
---@param count? integer 数量（默认 1）/ Count (default 1)
---@return integer? given
function Player:give_item(item_id, count) end

--- 检查背包（不含装备栏）是否至少持有指定数量的道具。
--- Check whether the player's bag contains at least `count` of `item_id`.
---@param item_id integer 道具 ID / Item ID
---@param count? integer 数量（默认 1）/ Required count (default 1)
---@return boolean
function Player:has_item(item_id, count) end

--- 从背包扣除指定数量的道具，数量不足时返回 false 且不扣除。
--- Remove `count` of `item_id` from bag; returns false without partial removal if insufficient.
---@param item_id integer 道具 ID / Item ID
---@param count? integer 数量（默认 1）/ Count to take (default 1)
---@return boolean ok
function Player:take_item(item_id, count) end

--- 消耗背包指定格位（`slot`）的道具数量（适合在 `sa.on_item` 内消耗当前使用格）。
--- Consume `count` items from a specific inventory bag slot.
---@param slot integer 背包格位索引 / Inventory slot index
---@param count? integer 消耗数量（默认 1）/ Count to consume (default 1)
---@return boolean ok
function Player:consume_slot(slot, count) end

--- 发放一只宠物到宠物栏（栏位已满或 ID 无效时返回 false）。
--- Give a pet (`enemy_id`) to the player at `level` (defaults to enemy LvMin).
---@param enemy_id integer 宠物/敌人 ID（见 gamedata/battle/enemy1.txt）/ Enemy ID
---@param level? integer 初始等级（<=0 或省略用 LvMin）/ Optional initial level
---@return boolean ok
function Player:give_pet(enemy_id, level) end

--- 读取该角色持久化的自定义键值（存入 SQLite `kv` 表 `lua:char:<id>:<key>`，缺失或为空返回 `nil`）。
--- Read per-character persistent custom data (returns `nil` when unset or empty).
---@param key string 数据键名 / Key name
---@return string?
function Player:get_data(key) end

--- 写入该角色持久化的自定义键值（传 `nil` 清空该键）。
--- Write per-character persistent custom data (pass `nil` to clear).
---@param key string 数据键名 / Key name
---@param val string|number|boolean|nil 存储值（nil 表示清空）/ Value to store
function Player:set_data(key, val) end

--- 弹出单确定按钮提示框（可选确定后回调）。
--- Show an alert dialog with an OK button and optional callback.
---@param text string 提示正文 / Alert text
---@param on_ok? fun() 点击确定后的回调 / Optional callback on OK
function Player:alert(text, on_ok) end

--- 弹出是/否确认框，玩家选择后回调 `fn(yes)`。
--- Show a Yes/No confirmation dialog and invoke `fn(yes)` on reply.
---@param text string 询问正文 / Confirmation prompt
---@param fn fun(yes: boolean) 选择回调（true=是，false=否）/ Reply callback
function Player:confirm(text, fn) end

--- 弹出多选菜单框（每行 <= 40 半角字节，标题行数 + 选项数 <= 10）。
--- 玩家点击选项时回调 `fn(index, label)`（1-based）；取消或关闭时回调 `fn(nil, nil)`。
--- Show a selection menu; invokes `fn(index, label)` on choice or `fn(nil, nil)` on cancel.
---@param title string 菜单标题（可用 `\n` 分多行）/ Header text
---@param options string[] 选项列表 / Option labels
---@param fn fun(index: integer?, label: string?) 选择回调 / Reply callback
function Player:select(title, options, fn) end

--- 弹出文本输入框，玩家提交时回调 `fn(text)`，取消时回调 `fn(nil)`。
--- Show a text input dialog; invokes `fn(text)` on submit or `fn(nil)` on cancel.
---@overload fun(self: Player, prompt: string, fn: fun(text: string?))
---@param prompt string 提示文字 / Prompt text
---@param opts_or_fn InputOpts|fun(text: string?) 输入框选项或回调函数 / Options or callback
---@param fn? fun(text: string?) 回调函数（当第 2 参数为表时必填）/ Callback when options provided
function Player:input(prompt, opts_or_fn, fn) end

--- 发起自定义脚本战斗，战后回调 `fn(result, survivors)`（`fn` 可省略）。
--- Start a scripted battle; optionally invokes `fn(result, survivors)` when battle concludes.
---@param opts BattleOpts 战斗配置（敌人列表与可选关联 NPC）/ Battle options
---@param fn? fun(result: BattleResult, survivors: Player[]) 可选战后回调（survivors 恒为数组表）/ Optional battle end callback
---@return boolean ok 无法开战时返回 false / True if started, false otherwise
---@return string? err 失败原因（如 `"stale npc handle"`）/ Optional error reason
function Player:start_battle(opts, fn) end

--- 线路日志工具 / Line-scoped logger
---@class SaLog
local SaLog = {}

--- 输出 INFO 级脚本日志。
--- Log an informational message.
---@param msg string
function SaLog.info(msg) end

--- 输出 WARN 级脚本日志。
--- Log a warning message.
---@param msg string
function SaLog.warn(msg) end

--- 输出 ERROR 级脚本日志。
--- Log an error message.
---@param msg string
function SaLog.error(msg) end

--- 当前线路世界管理接口 / World management namespace (`sa.world`)
---@class SaWorld
local SaWorld = {}

--- 获取当前线路名称（如 `"一线"`）。
--- Return the current line name.
---@return string
function SaWorld.line_name() end

--- 向当前线路全部在线玩家发送全服广播（默认黄色 4）。
--- Broadcast an announcement to all online players on this line (default yellow = 4).
---@param text string 广播内容 / Announcement text
---@param color? ColorCode 颜色编号（默认 4 黄色）/ Color code (default 4)
function SaWorld.announce(text, color) end

--- 获取当前线路全部在线玩家句柄数组。
--- Return an array of handles for all currently online players on this line.
---@return Player[]
function SaWorld.online_players() end

--- 按角色名或角色 ID 查找当前在线玩家，未找到返回 `nil`。
--- Find an online player by character name or numeric ID, or `nil` if not found.
---@param name_or_id string|integer 角色名或角色 ID / Character name or ID
---@return Player?
function SaWorld.find_player(name_or_id) end

--- 在指定坐标附近半径内寻找一个可行走、非传送点且无实体占用的空地格。
--- 找到返回 `x, y`；未找到返回 `nil`。
--- Find a walkable, warp-free, unoccupied tile within `radius` of `(x, y)`.
---@param floor integer 楼层 ID / Floor ID
---@param x integer 中心 X / Center X
---@param y integer 中心 Y / Center Y
---@param radius? integer 搜索半径（默认 4）/ Search radius (default 4)
---@return integer? x
---@return integer? y
function SaWorld.find_free_tile(floor, x, y, radius) end

--- 动态刷出一名脚本 NPC（ID >= 3000000），热重载或销毁时自动同步清理。
--- Spawn a dynamic script NPC (auto-cleaned on reload/unload).
---@param opts SpawnNpcOpts NPC 创建配置 / Spawn options
---@return Npc
function SaWorld.spawn_npc(opts) end

--- 全局持久化 KV 存储（内存缓存读 + 异步合并落盘到 SQLite `kv` 表）
--- Persistent world key-value store (`sa.kv`).
---@class SaKV
local SaKV = {}

--- 读取持久化的全局 KV 字符串；不存在或为空时返回 `nil`。
--- Get a persisted KV string, or `nil` if missing/empty.
---@param key string 键名 / Key
---@return string?
function SaKV.get(key) end

--- 写入持久化 KV 字符串（传 `nil` 清空该键）。
--- Set a persisted KV value (pass `nil` to clear).
---@param key string 键名 / Key
---@param val string|number|boolean|nil 存储值 / Value
function SaKV.set(key, val) end

--- StoneAge GoLua 脚本全局根命名空间
--- Root StoneAge GoLua scripting namespace.
---@class SaNamespace
---@field log SaLog 日志接口 / Structured logger
---@field world SaWorld 世界管理与动态 NPC / World & dynamic NPC API
---@field kv SaKV 全局键值持久化 / Persistent KV store
sa = {}

--- 返回当前服务器 Unix 时间戳（秒，替代受禁用的 `os.time`）。
--- Return current Unix timestamp in seconds.
---@return integer
function sa.now() end

--- 返回单调/毫秒级时间戳（毫秒）。
--- Return millisecond timestamp.
---@return integer
function sa.clock_ms() end

--- 监听世界生命周期或玩家事件。
--- Register a listener for world/player events.
---@overload fun(event: "login", fn: fun(player: Player))
---@overload fun(event: "logout", fn: fun(player: Player))
---@overload fun(event: "battle_end", fn: fun(player: Player, result: BattleResult, npc_id: integer?))
---@overload fun(event: "level_up", fn: fun(player: Player, new_level: integer, old_level: integer))
---@param event EventName 事件名称 / Event name
---@param fn function 事件回调 / Event callback
function sa.on(event, fn) end

--- 拦截指定道具 ID 的使用行为；回调返回 `true` 表示已由脚本接管处理。
--- Hook item usage for `item_id`; return `true` from `fn` to suppress default handling.
---@param item_id integer 道具 ID / Item ID
---@param fn fun(player: Player, slot: integer, target: integer): boolean? 使用回调 / Item use hook
function sa.on_item(item_id, fn) end

--- 注册脚本斜杠命令（默认 `gm_only = true`）：
--- - `gm_only = true`（默认）：仅 GM 可通过 `/lua <subcmd> [args]` 调用；
--- - `gm_only = false`：普通玩家与 GM 均可直接在聊天栏输入顶层 `/<subcmd> [args]` 调用（不可覆盖内置 `/tell` 或原生 GM 命令）。
--- Register a script command (`gm_only = true` via GM-only `/lua <subcmd>`, `gm_only = false` via public `/<subcmd>`).
---@overload fun(subcmd: string, fn: fun(player: Player, args: string))
---@param subcmd string 命令名（如 `"quiz"`、`"siege"`）/ Command name
---@param opts_or_fn CommandOpts|fun(player: Player, args: string) 命令选项或回调 / Options or handler
---@param fn? fun(player: Player, args: string) 命令处理函数（当第 2 参数为表时必填）/ Handler function
function sa.on_command(subcmd, opts_or_fn, fn) end

--- 注册脚本热重载或关服卸载前的收尾回调（底层 NPC/定时器/窗口会自动清理）。
--- Register a cleanup callback invoked before reload or server shutdown.
---@param fn fun() 卸载回调 / Unload hook
function sa.on_unload(fn) end

--- 注册单次延迟定时器，返回定时器 ID。
--- Schedule a one-shot timer after `ms` milliseconds and return its timer ID.
---@param ms integer 延迟毫秒数 / Delay in milliseconds
---@param fn fun() 触发回调 / Timer callback
---@return integer timer_id
function sa.after(ms, fn) end

--- 注册循环间隔定时器，返回定时器 ID。
--- Schedule a repeating timer every `ms` milliseconds and return its timer ID.
---@param ms integer 间隔毫秒数 / Interval in milliseconds
---@param fn fun() 触发回调 / Timer callback
---@return integer timer_id
function sa.every(ms, fn) end

--- 取消尚未触发或运行中的定时器。
--- Cancel a scheduled timer by ID.
---@param timer_id integer 定时器 ID / Timer ID
---@return boolean ok 定时器存在且成功取消返回 true / True if cancelled
function sa.cancel_timer(timer_id) end
