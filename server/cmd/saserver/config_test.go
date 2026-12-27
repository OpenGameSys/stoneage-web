package main

import (
	"path/filepath"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

// config.local.yaml 只写 rules 的一两项时，其余的项目要保留原来的值。
func TestRulesPartialOverride(t *testing.T) {
	cfg := defaultConfig()
	if err := yaml.Unmarshal([]byte("rules:\n  expRate: 2.5\n  shareExp: false\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	r, err := cfg.Rules.world()
	if err != nil {
		t.Fatal(err)
	}
	if r.ExpRate != 2.5 || r.ShareExp || r.TurnTime != 30*time.Second || r.GroundGold != 1800*time.Second || r.FamilyFee != 10000 {
		t.Errorf("盖掉两项后的规则不对：%+v", r)
	}
	cfg.Rules.TurnTime = 1
	if _, err := cfg.Rules.world(); err == nil {
		t.Error("turnTime 1 秒应该不行")
	}
}

func TestScriptConfigValidationAndPaths(t *testing.T) {
	cfg := defaultConfig()
	if cfg.Scripts != "" || cfg.ScriptCPULimit != 0 || cfg.ScriptMemLimitMB != 0 {
		t.Fatalf("默认应关闭脚本：%+v", cfg)
	}
	if err := finalizeConfig(&cfg, "/app"); err != nil {
		t.Fatalf("空 scripts 默认配置应通过：%v", err)
	}
	if cfg.Scripts != "" {
		t.Fatalf("空 scripts 不应被解析成路径：%q", cfg.Scripts)
	}

	if err := yaml.Unmarshal([]byte("scripts: scripts\nscriptCpuLimit: 500000\nscriptMemLimitMB: 16\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	if err := checkKeys([]byte("scripts: scripts\nscriptCpuLimit: 500000\nscriptMemLimitMB: 16\n"), "config.yaml", &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Warnings) != 0 {
		t.Fatalf("scripts 相关键不应产生警告：%v", cfg.Warnings)
	}
	if err := finalizeConfig(&cfg, "/app"); err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join("/app", "scripts"); cfg.Scripts != want {
		t.Fatalf("相对路径 scripts 应解析为 %q，实际 %q", want, cfg.Scripts)
	}

	badCPU := defaultConfig()
	badCPU.ScriptCPULimit = -1
	if err := finalizeConfig(&badCPU, "/app"); err == nil {
		t.Error("负数 scriptCpuLimit 应报错")
	}

	badMem := defaultConfig()
	badMem.ScriptMemLimitMB = -1
	if err := finalizeConfig(&badMem, "/app"); err == nil {
		t.Error("负数 scriptMemLimitMB 应报错")
	}
}
