# StoneAge GoLua 脚本开发与运维速查手册

本服务端内置基于 `github.com/arnodel/golua v0.4.1` 的轻量级 Lua 脚本引擎。每条游戏线路（`world.World`）拥有独立沙箱虚拟机，全部回调在世界主协程内同步无锁执行，未启用时零内存、零协程开销。

---

## 1. 快速启用（`config.local.yaml`）

`config.yaml` 默认 `scripts: ""`（关闭脚本引擎）。建议在同目录的 `config.local.yaml` 中覆盖开启，避免污染主配置：

```yaml
scripts: scripts
# 可选配额（<=0 使用默认值：单次回调 2,000,000 CPU / 8 MiB 内存）
# scriptCpuLimit: 2000000
# scriptMemLimitMB: 8
```

- 相对路径以配置文件所在目录为基准，`scripts` 会加载 `<scripts>/init.lua`。
- 配套的 `scripts/.luarc.json` 与 `scripts/api.meta.lua` 为 VS Code（LuaLS）提供完整的类型检查与中英文悬停提示。

---

## 2. 10 秒功能自检与内置样板

启用脚本并启动服务端后，`scripts/init.lua` 会加载 3 个开箱即用的样板模块：

### 2.1 零等待猜题自检（`examples/quiz_test.lua`）
1. 任意普通玩家或 GM 登录游戏后，在任意地图聊天栏输入：
   ```text
   /quiz
   ```
   无需跑图或等待定时器，立即依次触发 `p:select`（常识四选一）→ `p:input`（实时算术验证）→ `p:confirm`（稳拿奖励或挑战翻倍附加题），并即时发放石币与道具（`1234` 小块肉 / `24147` 一倍智慧之果）。
   > 注：公开命令（`gm_only = false`）直接作为顶层 `/<命令名>` 开放给玩家；而 `/lua` 与 `/reloadlua` 严格仅对 GM 生效，普通玩家无法调用或探知。
2. 输入 `/quiz stats` 查看个人持久化战绩（`quiz_total`、`quiz_best_streak`）。
3. 萨姆吉尔村中央广场（楼层 `1000`，坐标 `(76, 94)`）同时刷出动态 NPC **「猜题考官」**，点击对话效果相同。

### 2.2 日常活动使者（`examples/welcome_npc.lua`）
- 位于萨姆吉尔村储存点旁（楼层 `1000`，坐标 `(92, 98)`）的动态 NPC **「活动使者」**：
  - **每日签到**：基于 `sa.now()` 按东八区日历防重（`checkin_day`），每日领取 `2000` 石币与回复药水。
  - **口令兑换**：输入 `SA2026` 或 `WELCOME` 领取欢迎宠「黑乌力 Lv.1」与「小块肉 x2」（每角色限一次）。
  - **快速恢复 / 活动记录**：一键回满状态并查看个人活动累计数据。

### 2.3 萨姆吉尔村怪物攻城（`examples/monster_siege.lua`）
GM 在聊天栏或 GM 面板使用 `/lua siege` 控制活动（需账号在 `gms` 列表中）：
- `/lua siege start`：全服广播 10 秒预告后在萨姆吉尔村广场（`1000`）刷出第 1 波怪物。
- `/lua siege start now`：跳过倒计时，**0 秒立即刷出第 1 波**（推荐测试用）。
- `/lua siege status`：查看当前状态、波次与剩余怪物数量。
- `/lua siege stop`：立即中止攻城并清理所有攻城怪物与定时器。
- 流程包含 3 波递进（小怪先锋 → 人龙精英 → 暴龙王 Boss 战），攻城怪在萨姆吉尔村开阔广场自然走动巡逻（内置多格建筑占地、斜走防切屋角、传送点与实体避让检测，战斗中自动停步），支持单人/组队击破分红与 15 分钟超时自动清场。

---

## 3. 热重载（`/reloadlua`）工作流与安全机制

修改 `scripts/` 下的脚本后，无需重启服务端，GM 直接在游戏内执行 `/reloadlua`（或在 GM 图形面板「管理」分组点击 **reloadlua**）：

1. **原子校验与失败回滚**：引擎先在隔离的候选 VM 中重新执行 `init.lua`。若存在语法错误、非法 `require` 或初始化超时，候选 VM 会立即回滚并向 GM 报错（含具体文件名与行号），**原有线上 NPC、定时器与活动继续正常运行不中断**。
2. **托管资源自动清理**：新 VM 加载成功后，引擎自动执行旧 VM 的 `sa.on_unload` 回调、销毁全部旧动态 NPC（广播 `ObjDisappear`）、取消全部旧定时器与挂起弹窗回调，随后无缝切换至新 VM。
3. **跨重载持久化原则**：请将需要跨 `/reloadlua` 保留的数据存入 `p:set_data(k, v)` 或 `sa.kv.set(k, v)`，不要依赖模块内的 Lua `local` 表长期保存玩家战绩。

---

## 4. API 速查表

完整签名与参数注释见 `scripts/api.meta.lua`。

| 分类 | 常用接口 | 说明 |
|---|---|---|
| **时间与日志** | `sa.now()` / `sa.clock_ms()` / `sa.log.info(msg)` | Unix 秒、毫秒时间戳、结构化日志 |
| **事件与钩子** | `sa.on(event, fn)` / `sa.on_item(id, fn)` / `sa.on_command(sub, opts, fn)` / `sa.on_unload(fn)` | 事件：`login`, `logout`, `battle_end`, `level_up` |
| **定时器** | `sa.after(ms, fn)` / `sa.every(ms, fn)` / `sa.cancel_timer(id)` | 热重载时自动全量回收 |
| **世界与持久化** | `sa.world.announce(text, color?)` / `sa.world.spawn_npc(opts)` / `sa.world.find_free_tile(...)` / `sa.kv.get` / `sa.kv.set` | 动态 NPC ID >= `3000000`；KV 异步落盘 |
| **`Npc` 句柄** | `npc:id()`, `npc:is_valid()`, `npc:pos()`, `npc:say(text)`, `npc:step(dir)`, `npc:turn(dir)`, `npc:roam(r?, ax?, ay?)`, `npc:move(...)`, `npc:despawn()`, `npc:in_battle()`, `npc:on_talk(fn)` | `step`/`roam` 内置四重障碍防穿模检测；重载或销毁后 `is_valid()` 为 `false` |
| **`Player` 属性** | `p:is_online()`, `p:id()`, `p:name()`, `p:is_gm()`, `p:level()`, `p:trans()`, `p:gold()`, `p:fame()`, `p:pos()`, `p:in_battle()` | 离线后查询返回 `nil` / `false` |
| **`Player` 操作** | `p:sys_msg`, `p:warp`, `p:heal`, `p:add_gold`, `p:add_exp`, `p:add_fame`, `p:give_item`, `p:has_item`, `p:take_item`, `p:consume_slot`, `p:give_pet`, `p:get_data`, `p:set_data` | `set_data(k, nil)` 清空键值 |
| **弹窗与战斗** | `p:alert`, `p:confirm`, `p:select`, `p:input`, `p:start_battle(opts, fn)` | 闭包回调自动绑定一次性 token |

---

## 5. Lua 5.4 严格子集、沙箱限制与弹窗排版约定

1. **严格 Lua 5.4 子集**：
   - `arnodel/golua` v0.4.1 支持现代 Lua 语法（含 Lua 5.5 特性如 `global` 关键字），为同时兼容 VS Code LuaLS（Lua 5.4）与服务端运行时，**严禁将任何变量或函数命名为 `global`**，禁止隐式全局变量，模块顶层一律使用 `local`。
2. **沙箱白名单与配额**：
   - 仅开放 `base`（已剔除 `dofile`、`loadfile`、`load`、`collectgarbage`）、`math`、`string`、`table`、`utf8`、`coroutine`。
   - `collectgarbage`、`io`、`os`、`debug`、`go`、`package` 均为 `nil`。时间计算请使用 `sa.now()` / `sa.clock_ms()`。
   - `require(mod)` 严格限制在 `scripts/` 目录内，自动拦截 `..`、绝对路径、符号链接逃逸与 `*.meta.lua`。
   - 每次回调均受 CPU 与内存硬配额限制；死循环或内存炸弹会被硬熔断并记录错误日志，不会拖垮所在世界线路。
3. **客户端 `NpcWindow` 排版限制**：
   - 客户端弹窗单行最大宽度为 **40 个半角字节**（1 个全角汉字占 2 字节，ASCII 占 1 字节）。
   - `p:select(title, options, fn)` 最多显示 **10 行**，请确保 `标题行数 + #options <= 10`（标题不超过 7 行），且每行不超过 40 半角字节，避免自动折行错位。
4. **常用色号参考**（`p:sys_msg` / `sa.world.announce`）：
   - `0` 白色、`1` 青色、`4` 黄色（默认）、`5` 绿色、`6` 红色。
