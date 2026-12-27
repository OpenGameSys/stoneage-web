-- StoneAge GoLua 脚本引擎总入口 (Lua 5.4 严格子集)
-- StoneAge GoLua Scripting Entry Point

local line = sa.world.line_name()
sa.log.info(string.format("[init] 正在为线路 [%s] 加载 Lua 脚本...", line))

local modules = {
    "examples.quiz_test",
    "examples.welcome_npc",
    "examples.monster_siege",
}

for _, mod in ipairs(modules) do
    require(mod)
end

sa.log.info(string.format("[init] 线路 [%s] 已成功加载 %d 个脚本模块。", line, #modules))
