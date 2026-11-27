package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"sa/server/internal/world"
)

// Config 是 h5/config.yaml。同目录的 config.local.yaml（不进 git）里写的项目会盖掉 config.yaml 的，开发时用它写 GM 账号。

// 文件里的相对路径都以 config.yaml 所在的目录为准。
type Config struct {
	Warnings []string `yaml:"-"` // 读设定时发现的问题（写错层级、不认得的项目），开机时记进日志
	Addr     string      `yaml:"addr"`    // 监听地址
	Data     string      `yaml:"data"`    // 原版 gmsv 数据（含 map/ 与 npc/）
	DB       string      `yaml:"db"`      // SQLite 数据库文件
	Assets   string      `yaml:"assets"`  // 导出的网页资源（tools/asset-export 生成）
	Client   string      `yaml:"client"`  // 客户端页面（含 index.html 与 dist/）
	Origins  []string    `yaml:"origins"` // 额外允许的页面来源（默认只允许同源）
	GMs      []string    `yaml:"gms"`     // GM 的账号名（可以多个）：有 GM 指令选单、能用 GM 指令
	Groups   []LineGroup `yaml:"groups"`  // 大区与线路
	TLSCert  string      `yaml:"tlsCert"` // 给了就用 HTTPS / WSS（PEM 证书与私钥；对外时账号密码才不是明文）
	TLSKey   string      `yaml:"tlsKey"`
	Log      string      `yaml:"log"`      // 日志等级：debug / info / warn / error
	MaxChars int         `yaml:"maxChars"` // 每个账号的角色位（原版 2）
	Rules    RulesConfig `yaml:"rules"`    // 游戏规则（world.Rules）
}

// RulesConfig 是 config.yaml 的 rules，对应 world.Rules（时间都以秒为单位）。没写的项目用原版的值。
type RulesConfig struct {
	ExpRate       float64 `yaml:"expRate"`        // 战斗经验倍率
	ShareExp      bool    `yaml:"shareExp"`       // 我方整队打倒的敌人都算自己的，各自按自己的等级折算拿一份（false：原版的谁打倒谁拿）
	DropRate      float64 `yaml:"dropRate"`       // 战利品机率倍率
	EncounterRate float64 `yaml:"encounterRate"`  // 遇敌机率倍率（0 不会遇敌）
	TurnTime      int     `yaml:"turnTime"`       // 每回合选指令的秒数
	LevelUpPoints int     `yaml:"levelUpPoints"`  // 每升一级的加点
	GroundItem    int     `yaml:"groundItem"`     // 地上的道具几秒后消失
	GroundPet     int     `yaml:"groundPet"`      // 地上的宠物几秒后消失
	GroundGold    int     `yaml:"groundGold"`     // 地上的石币几秒后消失
	FamilyFee     int     `yaml:"familyFee"`      // 成立家族的手续费
	NoEscape      []int   `yaml:"noEscapeFloors"` // 逃不掉的楼层（按逃跑改成防御）
	WorldTrans    int     `yaml:"worldTrans"`     // 世界频道要几转
	WorldLevel    int     `yaml:"worldLevel"`     // 世界频道要几级
	WorldFame     int     `yaml:"worldFame"`      // 世界频道每句扣的声望（内部值，100 = 1 点）
	AllServTrans  int     `yaml:"allServTrans"`   // 星球频道（跨线路）要几转
	AllServLevel  int     `yaml:"allServLevel"`   // 星球频道要几级
	AllServFame   int     `yaml:"allServFame"`    // 星球频道每句扣的声望
	BusStep       int     `yaml:"busStep"`        // 长毛象巴士 / 加美航空每走一步的毫秒数（越小越快，100..2000）
	VendorTax     int     `yaml:"vendorTax"`      // 摆摊卖出时抽的税（百分比，0..100；原版 0）
	WalkSpeed     float64 `yaml:"walkSpeed"`      // 走路速度倍数（0.25..16，1 是原版）
	BattleSpeed   float64 `yaml:"battleSpeed"`    // 战斗演出的速度倍数（0.25..4，1 是原版）
	PetDeathLoss  float64 `yaml:"petDeathLoss"`   // 宠物倒下扣掉几级的成长（0..10；0 不扣，照原版）
	EnemyGuard    float64 `yaml:"enemyGuardRate"` // 敌人选防御的机会倍率（0..1；1 原版，0 不防御）
	FlyMode       bool    `yaml:"flyMode"`        // GM 爽感模式：玩家与宠物的攻击对野怪必定一下击飞（额外新功能；只在野外遇怪生效）
	FreeRideColor bool    `yaml:"freeRideColor"`  // GM 自由骑乘：四色老虎与雷龙不限人物发色（额外新功能；/freeride 可运行时切换）
	MissileSpeed  float64 `yaml:"missileSpeed"`   // 战斗里飞行物（弓箭等）的速度倍数（0.25..4，1 是原版每帧 32 像素）
	FlySpeed      float64 `yaml:"flySpeed"`       // 被击飞飞出画面的速度倍数（0.25..4，1 是原版每帧 63 像素）
	BowDuckBonus  float64 `yaml:"bowDuckBonus"`   // 攻方用弓时守方闪避率的加成（20 是原版，0 = 用弓不会更容易被闪开）
}

func rulesConfig(r world.Rules) RulesConfig {
	return RulesConfig{ExpRate: r.ExpRate, ShareExp: r.ShareExp, DropRate: r.DropRate, EncounterRate: r.EncounterRate,
		TurnTime: int(r.TurnTime / time.Second), LevelUpPoints: r.LevelUpPoints, GroundItem: int(r.GroundItem / time.Second),
		GroundPet: int(r.GroundPet / time.Second), GroundGold: int(r.GroundGold / time.Second), FamilyFee: r.FamilyFee,
		NoEscape: r.NoEscapeFloors, WorldTrans: r.WorldTrans, WorldLevel: r.WorldLevel, WorldFame: r.WorldFame, AllServTrans: r.AllServTrans, AllServLevel: r.AllServLevel, AllServFame: r.AllServFame, BusStep: int(r.BusStep / time.Millisecond), VendorTax: r.VendorTax, WalkSpeed: r.WalkSpeed, BattleSpeed: r.BattleSpeed, PetDeathLoss: r.PetDeathLoss, EnemyGuard: r.EnemyGuardRate, FlyMode: r.FlyMode, FreeRideColor: r.FreeRideColor, MissileSpeed: r.MissileSpeed, FlySpeed: r.FlySpeed, BowDuckBonus: r.BowDuckBonus}
}

// world 检查数值的范围，换成 world.Rules。
func (c RulesConfig) world() (world.Rules, error) {
	sec := func(n int) time.Duration { return time.Duration(n) * time.Second }
	switch {
	case c.ExpRate < 0 || c.DropRate < 0 || c.EncounterRate < 0:
		return world.Rules{}, errors.New("rules：倍率不能是负数")
	case c.TurnTime < 5 || c.TurnTime > 300:
		return world.Rules{}, errors.New("rules.turnTime 要在 5..300 秒")
	case c.BusStep < 100 || c.BusStep > 2000:
		return world.Rules{}, errors.New("rules.busStep 要在 100..2000 毫秒")
	case c.VendorTax < 0 || c.VendorTax > 100:
		return world.Rules{}, errors.New("rules.vendorTax 要在 0..100")
	case c.WalkSpeed < 0.25 || c.WalkSpeed > 16:
		return world.Rules{}, errors.New("rules.walkSpeed 要在 0.25..16")
	case c.BattleSpeed < 0.25 || c.BattleSpeed > 16:
		return world.Rules{}, errors.New("rules.battleSpeed 要在 0.25..16")
	case c.MissileSpeed < 0.25 || c.MissileSpeed > 4:
		return world.Rules{}, errors.New("rules.missileSpeed 要在 0.25..4")
	case c.FlySpeed < 0.25 || c.FlySpeed > 4:
		return world.Rules{}, errors.New("rules.flySpeed 要在 0.25..4")
	case c.EnemyGuard < 0 || c.EnemyGuard > 1:
		return world.Rules{}, errors.New("rules.enemyGuardRate 要在 0..1")
	case c.PetDeathLoss < 0 || c.PetDeathLoss > 10:
		return world.Rules{}, errors.New("rules.petDeathLoss 要在 0..10")
	case c.BowDuckBonus < 0 || c.BowDuckBonus > 100:
		return world.Rules{}, errors.New("rules.bowDuckBonus 要在 0..100")
	case c.LevelUpPoints < 0 || c.FamilyFee < 0:
		return world.Rules{}, errors.New("rules.levelUpPoints、familyFee 不能是负数")
	case c.GroundItem < 1 || c.GroundPet < 1 || c.GroundGold < 1:
		return world.Rules{}, errors.New("rules.groundItem / groundPet / groundGold 至少 1 秒")
	case c.WorldTrans < 0 || c.WorldLevel < 0 || c.WorldFame < 0 || c.AllServTrans < 0 || c.AllServLevel < 0 || c.AllServFame < 0:
		return world.Rules{}, errors.New("rules.worldTrans / worldLevel / worldFame / allServ* 不能是负数")
	}
	return world.Rules{ExpRate: c.ExpRate, ShareExp: c.ShareExp, DropRate: c.DropRate, EncounterRate: c.EncounterRate,
		TurnTime: sec(c.TurnTime), LevelUpPoints: c.LevelUpPoints, GroundItem: sec(c.GroundItem), GroundPet: sec(c.GroundPet),
		GroundGold: sec(c.GroundGold), FamilyFee: c.FamilyFee,
		NoEscapeFloors: c.NoEscape, WorldTrans: c.WorldTrans, WorldLevel: c.WorldLevel, WorldFame: c.WorldFame, AllServTrans: c.AllServTrans, AllServLevel: c.AllServLevel, AllServFame: c.AllServFame, BusStep: time.Duration(c.BusStep) * time.Millisecond, VendorTax: c.VendorTax, WalkSpeed: c.WalkSpeed, BattleSpeed: c.BattleSpeed, PetDeathLoss: c.PetDeathLoss, EnemyGuardRate: c.EnemyGuard, FlyMode: c.FlyMode, FreeRideColor: c.FreeRideColor, MissileSpeed: c.MissileSpeed, FlySpeed: c.FlySpeed, BowDuckBonus: c.BowDuckBonus}, nil

}

type LineGroup struct {
	Name  string   `yaml:"name"`
	Lines []string `yaml:"lines"`
}

func defaultConfig() Config {
	return Config{Addr: "127.0.0.1:8800", Data: "gamedata", DB: "bin/saserver.db", Assets: "assets", Client: "client",
		Groups: []LineGroup{{Name: "石器时代", Lines: []string{"一线", "二线", "三线"}}},
		Log:    "info", MaxChars: 2, Rules: rulesConfig(world.DefaultRules())}
}

// findConfig 先找当前目录的 config.yaml，再找执行档上一层（bin/ 的上一层就是 h5/）。
func findConfig() (string, error) {
	cands := []string{"config.yaml"}
	if exe, err := os.Executable(); err == nil {
		cands = append(cands, filepath.Join(filepath.Dir(exe), "..", "config.yaml"))
	}
	for _, c := range cands {
		if _, err := os.Stat(c); err == nil {
			return filepath.Abs(c)
		}
	}
	return "", fmt.Errorf("找不到 config.yaml（找过 %v）", cands)
}

// yamlKeys 是结构体的 yaml 名字（不含 "-"）。
func yamlKeys(t reflect.Type) map[string]bool {
	m := map[string]bool{}
	for i := 0; i < t.NumField(); i++ {
		if k, _, _ := strings.Cut(t.Field(i).Tag.Get("yaml"), ","); k != "" && k != "-" {
			m[k] = true
		}
	}
	return m
}

// checkKeys 找出设定档里不认得的项目：rules 底下的项目写到了最上层（例如 walkSpeed: 3 没缩进到 rules: 底下）时照样套进 rules、
// 记一条警告；其余不认得的只记警告（拼错的项目原本会被悄悄略过，看起来像设定没生效）。
func checkKeys(b []byte, file string, cfg *Config) error {
	var raw map[string]any
	if err := yaml.Unmarshal(b, &raw); err != nil || raw == nil {
		return nil
	}
	top, rules := yamlKeys(reflect.TypeOf(Config{})), yamlKeys(reflect.TypeOf(RulesConfig{}))
	for k, v := range raw {
		switch {
		case top[k]:
		case rules[k]:
			one, _ := yaml.Marshal(map[string]any{k: v})
			if err := yaml.Unmarshal(one, &cfg.Rules); err != nil {
				return fmt.Errorf("%s 的 %s：%w", file, k, err)
			}
			cfg.Warnings = append(cfg.Warnings, fmt.Sprintf("%s：%s 是游戏规则，应该写在 rules: 底下（这次照样套用了）", filepath.Base(file), k))
		default:
			cfg.Warnings = append(cfg.Warnings, fmt.Sprintf("%s：不认得的设定 %s，没有作用", filepath.Base(file), k))
		}
	}
	if r, ok := raw["rules"].(map[string]any); ok {
		for k := range r {
			if !rules[k] {
				cfg.Warnings = append(cfg.Warnings, fmt.Sprintf("%s：rules 底下不认得的设定 %s，没有作用", filepath.Base(file), k))
			}
		}
	}
	return nil
}

func loadConfig() (Config, string, error) {
	cfg := defaultConfig()
	path, err := findConfig()
	if err != nil {
		return cfg, "", err
	}
	for _, p := range []string{path, filepath.Join(filepath.Dir(path), "config.local.yaml")} {
		b, err := os.ReadFile(p)
		if errors.Is(err, os.ErrNotExist) && p != path {
			continue
		}
		if err != nil {
			return cfg, path, err
		}
		if err := yaml.Unmarshal(b, &cfg); err != nil {
			return cfg, path, fmt.Errorf("%s：%w", p, err)
		}
		if err := checkKeys(b, p, &cfg); err != nil {
			return cfg, path, err
		}
	}
	base := filepath.Dir(path)
	for _, p := range []*string{&cfg.Data, &cfg.DB, &cfg.Assets, &cfg.Client, &cfg.TLSCert, &cfg.TLSKey} {
		if *p != "" && !filepath.IsAbs(*p) {
			*p = filepath.Join(base, *p)
		}
	}
	if (cfg.TLSCert == "") != (cfg.TLSKey == "") {
		return cfg, path, errors.New("tlsCert 与 tlsKey 要一起给")
	}

	if len(cfg.Groups) == 0 {
		return cfg, path, errors.New("groups 至少要有一个大区")
	}
	for _, g := range cfg.Groups {
		if g.Name == "" || len(g.Lines) == 0 {
			return cfg, path, fmt.Errorf("大区 %q 要有名字和至少一条线路", g.Name)
		}
	}
	if cfg.MaxChars < 1 || cfg.MaxChars > 8 {
		return cfg, path, errors.New("maxChars 要在 1..8")
	}
	if _, err := cfg.Rules.world(); err != nil {
		return cfg, path, err
	}
	return cfg, path, nil
}
