package script

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/arnodel/golua/lib/base"
	"github.com/arnodel/golua/lib/coroutine"
	"github.com/arnodel/golua/lib/mathlib"
	"github.com/arnodel/golua/lib/packagelib"
	"github.com/arnodel/golua/lib/stringlib"
	"github.com/arnodel/golua/lib/tablelib"
	"github.com/arnodel/golua/lib/utf8lib"
	rt "github.com/arnodel/golua/runtime"
)

type vmState struct {
	rt          *rt.Runtime
	reg         *registry
	scriptsRoot string // resolved EvalSymlinks + Abs root of ScriptsDir
	loaded      *rt.Table
	loading     map[string]bool
	moduleCount int
	playerMeta  *rt.Table
	npcMeta     *rt.Table
}

func newSandboxedVM(eng *engine, gen uint64) (*vmState, error) {
	absRoot, err := resolveRootDir(eng.cfg.ScriptsDir)
	if err != nil {
		return nil, err
	}

	r := rt.New(io.Discard)

	// Load ONLY whitelisted standard libraries (invoke Load directly to avoid packagelib registry).
	env := r.GlobalEnv()
	loaders := []packagelib.Loader{
		base.LibLoader,
		mathlib.LibLoader,
		stringlib.LibLoader,
		tablelib.LibLoader,
		utf8lib.LibLoader,
		coroutine.LibLoader,
	}
	for _, loader := range loaders {
		pkg, _ := loader.Load(r)
		if loader.Name != "" && !pkg.IsNil() {
			r.SetEnv(env, loader.Name, pkg)
		}
	}

	// Strip unsafe base globals and ensure forbidden stdlibs are nil.
	for _, name := range []string{
		"dofile",
		"loadfile",
		"load",
		"collectgarbage",
		"io",
		"os",
		"debug",
		"go",
		"package",
	} {
		r.SetEnv(env, name, rt.NilValue)
	}

	vm := &vmState{
		rt:          r,
		reg:         newRegistry(gen),
		scriptsRoot: absRoot,
		loaded:      rt.NewTable(),
		loading:     make(map[string]bool),
	}

	// Controlled require(modname) scoped strictly to ScriptsDir.
	rt.SolemnlyDeclareCompliance(
		rt.ComplyCpuSafe|rt.ComplyMemSafe,
		r.SetEnvGoFunc(env, "require", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
			return vm.luaRequire(eng, t, c)
		}, 1, false),
	)

	// Register Player and Npc metatables and global `sa` table.
	vm.playerMeta = buildPlayerMeta(r)
	vm.npcMeta = buildNpcMeta(r)
	installWorldAPI(eng, vm)

	return vm, nil
}

func resolveRootDir(dir string) (string, error) {
	if dir == "" {
		return "", ErrDisabled
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("script: resolve scripts dir: %w", err)
	}
	realPath, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("script: scripts dir: %w", err)
	}
	info, err := os.Stat(realPath)
	if err != nil {
		return "", fmt.Errorf("script: scripts dir: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("script: scripts dir is not a directory")
	}
	return realPath, nil
}

func (vm *vmState) resolveSafePath(modname string) (realFile string, relSlash string, err error) {
	if modname == "" {
		return "", "", errors.New("module name must not be empty")
	}
	if strings.ContainsRune(modname, 0) || strings.Contains(modname, "/") || strings.Contains(modname, "\\") || strings.Contains(modname, "..") {
		return "", "", fmt.Errorf("invalid module name %q", modname)
	}
	if filepath.IsAbs(modname) {
		return "", "", fmt.Errorf("invalid module name %q", modname)
	}
	lower := strings.ToLower(modname)
	if strings.HasSuffix(lower, ".meta.lua") || strings.HasSuffix(lower, ".meta") {
		return "", "", fmt.Errorf("cannot require metadata file %q", modname)
	}

	// Reject malformed dot segments like ".foo", "foo.", "foo..bar".
	parts := strings.Split(modname, ".")
	for _, p := range parts {
		if p == "" {
			return "", "", fmt.Errorf("invalid module name %q", modname)
		}
	}

	relPath := strings.Join(parts, string(filepath.Separator))
	candidates := []string{
		filepath.Join(vm.scriptsRoot, relPath+".lua"),
		filepath.Join(vm.scriptsRoot, relPath, "init.lua"),
	}

	for _, cand := range candidates {
		// Ensure lexical containment before hitting EvalSymlinks.
		lexRel, relErr := filepath.Rel(vm.scriptsRoot, cand)
		if relErr != nil || lexRel == "." || strings.HasPrefix(lexRel, "..") || filepath.IsAbs(lexRel) {
			continue
		}
		if _, statErr := os.Lstat(cand); statErr != nil {
			continue
		}
		realTarget, symErr := filepath.EvalSymlinks(cand)
		if symErr != nil {
			continue
		}
		realInfo, statErr := os.Stat(realTarget)
		if statErr != nil || realInfo.IsDir() {
			continue
		}
		rel, relErr := filepath.Rel(vm.scriptsRoot, realTarget)
		if relErr != nil || rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
			return "", "", fmt.Errorf("module %q escapes scripts directory", modname)
		}
		if strings.HasSuffix(strings.ToLower(realTarget), ".meta.lua") {
			return "", "", fmt.Errorf("cannot require metadata file %q", modname)
		}
		return realTarget, filepath.ToSlash(rel), nil
	}

	return "", "", fmt.Errorf("module %q not found", modname)
}

func (vm *vmState) resolveEntryFile(entry string) (realFile string, relSlash string, err error) {
	if entry == "" {
		entry = "init.lua"
	}
	if strings.ContainsRune(entry, 0) || strings.Contains(entry, "\\") || strings.Contains(entry, "..") {
		return "", "", fmt.Errorf("invalid entry file %q", entry)
	}
	if filepath.IsAbs(entry) || strings.HasPrefix(entry, "/") {
		return "", "", fmt.Errorf("invalid entry file %q", entry)
	}
	if strings.HasSuffix(strings.ToLower(entry), ".meta.lua") {
		return "", "", fmt.Errorf("invalid entry file %q", entry)
	}
	cand := filepath.Join(vm.scriptsRoot, filepath.FromSlash(entry))
	realTarget, symErr := filepath.EvalSymlinks(cand)
	if symErr != nil {
		if errors.Is(symErr, os.ErrNotExist) {
			return "", "", fmt.Errorf("entry file %q: not found", entry)
		}
		return "", "", fmt.Errorf("entry file %q: inaccessible", entry)
	}
	info, statErr := os.Stat(realTarget)
	if statErr != nil || info.IsDir() {
		return "", "", fmt.Errorf("entry file %q not found", entry)
	}
	rel, relErr := filepath.Rel(vm.scriptsRoot, realTarget)
	if relErr != nil || rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", "", fmt.Errorf("entry file %q escapes scripts directory", entry)
	}
	if strings.HasSuffix(strings.ToLower(realTarget), ".meta.lua") {
		return "", "", fmt.Errorf("invalid entry file %q", entry)
	}
	return realTarget, filepath.ToSlash(rel), nil
}

func (vm *vmState) luaRequire(eng *engine, t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
	if err := c.Check1Arg(); err != nil {
		return nil, err
	}
	modname, err := c.StringArg(0)
	if err != nil {
		return nil, err
	}

	key := rt.StringValue(modname)
	if cached := vm.loaded.Get(key); !cached.IsNil() {
		return c.PushingNext1(t.Runtime, cached), nil
	}
	if vm.loading[modname] {
		return nil, fmt.Errorf("circular require detected for %q", modname)
	}

	realFile, relSlash, err := vm.resolveSafePath(modname)
	if err != nil {
		return nil, err
	}

	src, err := os.ReadFile(realFile)
	if err != nil {
		return nil, fmt.Errorf("failed to read module %q", modname)
	}

	vm.loading[modname] = true
	defer delete(vm.loading, modname)

	clos, err := vm.rt.CompileAndLoadLuaChunk("@"+relSlash, src, rt.TableValue(vm.rt.GlobalEnv()))
	if err != nil {
		return nil, err
	}

	res, err := rt.Call1(t, rt.FunctionValue(clos), rt.StringValue(modname))
	if err != nil {
		return nil, err
	}
	if res.IsNil() {
		res = rt.BoolValue(true)
	}

	vm.rt.SetTable(vm.loaded, key, res)
	vm.moduleCount++
	return c.PushingNext1(t.Runtime, res), nil
}

func (e *engine) initLimits() (cpu uint64, memBytes uint64) {
	if e.cfg.CPULimit > 0 {
		if e.cfg.CPULimit > math.MaxUint64/5 {
			cpu = math.MaxUint64
		} else {
			cpu = e.cfg.CPULimit * 5
		}
	} else {
		cpu = DefaultInitCPULimit
	}

	memMB := DefaultInitMemMB
	if e.cfg.MemLimitMB > 0 {
		memMB = e.cfg.MemLimitMB * 5
	}
	memBytes = uint64(memMB) << 20
	return cpu, memBytes
}

func (e *engine) callbackLimits() (cpu uint64, memBytes uint64) {
	cpu = DefaultCPULimit
	if e.cfg.CPULimit > 0 {
		cpu = e.cfg.CPULimit
	}
	memMB := DefaultMemLimitMB
	if e.cfg.MemLimitMB > 0 {
		memMB = e.cfg.MemLimitMB
	}
	memBytes = uint64(memMB) << 20
	return cpu, memBytes
}

func (e *engine) runWithQuota(vm *vmState, cpu, memBytes uint64, op string, fn func(t *rt.Thread) error) (err error) {
	if vm == nil || vm.rt == nil {
		return ErrDisabled
	}
	th := vm.rt.MainThread()
	defer func() {
		if rec := recover(); rec != nil {
			err = fmt.Errorf("script panic in %s: %v", op, rec)
			e.logError(op, err, th)
		}
	}()

	ctx, callErr := th.CallContext(rt.RuntimeContextDef{
		HardLimits: rt.RuntimeResources{
			Cpu:    cpu,
			Memory: memBytes,
		},
	}, func() error {
		return fn(th)
	})

	if callErr != nil {
		var termErr rt.ContextTerminationError
		if errors.As(callErr, &termErr) || (ctx != nil && ctx.Status() == rt.StatusKilled) {
			wrapped := fmt.Errorf("%w: %s (%v)", ErrQuota, op, callErr)
			e.logError(op, wrapped, th)
			return wrapped
		}
		e.logError(op, callErr, th)
		return callErr
	}
	return nil
}

func (e *engine) logError(op string, err error, th *rt.Thread) {
	log := e.cfg.Log
	if log == nil {
		log = slog.Default()
	}
	var stack string
	if th != nil && th.CurrentCont() != nil {
		stack = th.Traceback("", th.CurrentCont())
	}
	if stack != "" {
		log.Error("script execution failed", "op", op, "err", err, "stack", stack)
	} else {
		log.Error("script execution failed", "op", op, "err", err)
	}
}
