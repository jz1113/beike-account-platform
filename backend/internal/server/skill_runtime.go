package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"meituan-novel-backend/internal/model"
)

var validPkgSpecRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._/\[\]@=<>!~+-]{0,120}$`)
var validBinNameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,60}$`)

func buildEnhancedPath() string {
	home, _ := os.UserHomeDir()
	candidates := []string{}
	if home != "" {
		candidates = append(candidates,
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, ".local", "go", "bin"),
		)
	}
	candidates = append(candidates,
		"/opt/homebrew/bin",
		"/usr/local/bin",
		"/usr/bin",
		"/bin",
	)
	if cur := os.Getenv("PATH"); cur != "" {
		candidates = append(candidates, cur)
	}
	return strings.Join(candidates, string(os.PathListSeparator))
}

func findRuntimeTool(name string) string {
	if !validBinNameRe.MatchString(name) {
		return ""
	}
	seen := make(map[string]bool)
	for _, dir := range filepath.SplitList(buildEnhancedPath()) {
		dir = strings.TrimSpace(dir)
		if dir == "" || seen[dir] {
			continue
		}
		seen[dir] = true
		candidates := []string{name}
		if runtime.GOOS == "windows" && filepath.Ext(name) == "" {
			candidates = append(candidates, name+".exe", name+".cmd", name+".bat")
		}
		for _, bin := range candidates {
			full := filepath.Join(dir, bin)
			info, err := os.Stat(full)
			if err != nil || info.IsDir() {
				continue
			}
			if runtime.GOOS == "windows" || info.Mode()&0o111 != 0 {
				return full
			}
		}
	}
	return ""
}

var sensitiveEnvKeyPatterns = []string{
	"SECRET",
	"TOKEN",
	"PASSWORD",
	"PASSWD",
	"API_KEY",
	"APIKEY",
	"ACCESS_KEY",
	"ACCESSKEY",
	"PRIVATE_KEY",
	"PRIVATEKEY",
	"DATABASE_URL",
	"DSN",
	"CREDENTIAL",
	"COOKIE",
	"AUTH",
	"SESSION",
	"SIGNING_KEY",
	"ENCRYPTION_KEY",
	"MASTER_KEY",
	"BEARER",
}

const errAdminOnlyExecutableSkill = "包含可执行脚本或第三方依赖的 Skill 仅限超级管理员上传与维护"

var executableSkillScriptExts = map[string]bool{
	".py":   true,
	".js":   true,
	".mjs":  true,
	".cjs":  true,
	".sh":   true,
	".bash": true,
	".zsh":  true,
	".rb":   true,
	".pl":   true,
	".ps1":  true,
	".bat":  true,
	".cmd":  true,
}

// isSensitiveEnvKey 判断环境变量键名是否包含敏感凭据关键词（大小写无关）
func isSensitiveEnvKey(key string) bool {
	upper := strings.ToUpper(strings.TrimSpace(key))
	if upper == "" {
		return true
	}
	for _, pat := range sensitiveEnvKeyPatterns {
		if strings.Contains(upper, pat) {
			return true
		}
	}
	return false
}

// isBuiltinSkillCode 判断 SkillCode 是否为平台内置受信任 Skill
func isBuiltinSkillCode(code string) bool {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case SkillCodeJdSeedCopywriting,
		SkillCodeJdSmartImageFilter,
		SkillCodeJdProductMultiview,
		SkillCodeJdGraphicPromptOrchestrator,
		SkillCodeJdVideoPromptOrchestrator,
		SkillCodeJdSeedAssetDistiller,
		SkillCodePhotographerComposition:
		return true
	default:
		return false
	}
}

// isExecutableScriptFileName 判断文件名或路径是否具有可执行脚本扩展名
func isExecutableScriptFileName(name string) bool {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(name)))
	return executableSkillScriptExts[ext]
}

// hasExecutableSkillFiles 判断 Skill 文件清单中是否包含可执行脚本文件
func hasExecutableSkillFiles(files []model.SkillFileEntry) bool {
	for _, f := range files {
		if isExecutableScriptFileName(f.Path) {
			return true
		}
	}
	return false
}

// hasRunSkillScriptTool 判断内置工具列表是否包含 run_skill_script（忽略大小写与首尾空白）
func hasRunSkillScriptTool(tools []string) bool {
	for _, t := range tools {
		if strings.EqualFold(strings.TrimSpace(t), "run_skill_script") {
			return true
		}
	}
	return false
}

func hasNonEmptyTrimmed(items []string) bool {
	for _, item := range items {
		if strings.TrimSpace(item) != "" {
			return true
		}
	}
	return false
}

// requiresAdminForSkillPayload 判断 Skill 是否包含可执行脚本、run_skill_script 或第三方依赖，仅限超级管理员维护
func requiresAdminForSkillPayload(sk model.CenterSkill, hasScriptFiles bool) (bool, string) {
	if hasScriptFiles || hasExecutableSkillFiles(sk.Files) {
		return true, errAdminOnlyExecutableSkill
	}
	if isBuiltinSkillCode(sk.SkillCode) {
		return true, errAdminOnlyExecutableSkill
	}
	if hasRunSkillScriptTool(sk.BuiltinTools) {
		return true, errAdminOnlyExecutableSkill
	}
	for _, t := range sk.RequiredTools {
		kind := strings.ToLower(strings.TrimSpace(t.Kind))
		if kind == "pip" || kind == "npm" || kind == "bin" {
			return true, errAdminOnlyExecutableSkill
		}
		if kind == "builtin" && strings.EqualFold(strings.TrimSpace(t.Name), "run_skill_script") {
			return true, errAdminOnlyExecutableSkill
		}
	}
	return false, ""
}

// skillStorageDirHasExecutableScripts 检查已落盘目录中是否存在可执行脚本文件，防止元数据缺失时绕过权限校验
func (s *Server) skillStorageDirHasExecutableScripts(sk model.CenterSkill) bool {
	if s == nil {
		return false
	}
	dir := s.resolveSkillStorageDir(sk)
	if dir == "" {
		return false
	}
	found := false
	_ = filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d == nil || d.IsDir() {
			return nil
		}
		if isExecutableScriptFileName(d.Name()) {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

func isCustomSkillScriptsDisabled() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("BEIKE_ALLOW_CUSTOM_SKILL_SCRIPTS")))
	return v == "0" || v == "false" || v == "off"
}

// isEmbeddedBuiltinScriptMatch 核验磁盘真实脚本文件是否与 //go:embed 内置签名脚本的 SHA-256 哈希完全一致
func isEmbeddedBuiltinScriptMatch(skillCode, relPath, realTarget string) bool {
	code := strings.ToLower(strings.TrimSpace(skillCode))
	if !isBuiltinSkillCode(code) {
		return false
	}
	relSlash := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(strings.TrimSpace(relPath))), "./")
	if relSlash == "" || relSlash == "." || strings.HasPrefix(relSlash, "/") || strings.HasPrefix(relSlash, "..") || strings.Contains(relSlash, "../") {
		return false
	}
	if strings.TrimSpace(realTarget) == "" {
		return false
	}
	embeddedRaw, err := builtinSkillsFS.ReadFile(path.Join("builtin_skills", code, relSlash))
	if err != nil || len(embeddedRaw) == 0 {
		return false
	}
	diskRaw, err := os.ReadFile(realTarget)
	if err != nil || len(diskRaw) != len(embeddedRaw) {
		return false
	}
	return sha256.Sum256(diskRaw) == sha256.Sum256(embeddedRaw)
}

// verifySkillHostExecTrust 复核 Skill 与待执行脚本是否具备合法宿主机脚本执行资格：
// 1. 仅当 SkillCode 属于平台内置 Skill 且磁盘 realTarget 内容与内置嵌入文件 SHA-256 完全一致时，直接作为内置签名脚本放行；
// 2. 其余场景（自定义 Skill 或内置目录内被篡改/追加的未签名脚本）一律降级走自定义脚本安全策略：
//    BEIKE_ALLOW_CUSTOM_SKILL_SCRIPTS=0 时一律拒绝，且必须由活跃超级管理员创建/维护（禁止身份歧义或非管理员历史脏数据）。
func (s *Server) verifySkillHostExecTrust(sk model.CenterSkill, cleanRel, realTarget string) error {
	if isEmbeddedBuiltinScriptMatch(sk.SkillCode, cleanRel, realTarget) {
		return nil
	}
	if isCustomSkillScriptsDisabled() {
		return fmt.Errorf("已禁用自定义 Skill 宿主机脚本执行（BEIKE_ALLOW_CUSTOM_SKILL_SCRIPTS=0），仅允许执行平台内置受信任 Skill")
	}
	actor := strings.TrimSpace(sk.UpdatedBy)
	if actor == "" || s == nil || s.store == nil {
		return fmt.Errorf("安全拦截：该自定义 Skill 缺少超级管理员维护记录，已拒绝在宿主机执行脚本")
	}
	users, err := s.store.ListUsers()
	if err != nil {
		return fmt.Errorf("安全拦截：无法核验 Skill 维护者角色，已拒绝在宿主机执行脚本")
	}
	matchedAdmin := false
	matchedNonAdmin := false
	for _, u := range users {
		sameNick := strings.TrimSpace(u.Nickname) != "" && strings.TrimSpace(u.Nickname) == actor
		sameUser := strings.TrimSpace(u.Username) != "" && strings.EqualFold(strings.TrimSpace(u.Username), actor)
		if !sameNick && !sameUser {
			continue
		}
		if u.Role == "admin" && u.Status == 1 {
			matchedAdmin = true
		} else {
			matchedNonAdmin = true
		}
	}
	if !matchedAdmin || matchedNonAdmin {
		return fmt.Errorf("安全拦截：该自定义 Skill 非超级管理员创建或维护，已拒绝在宿主机执行脚本")
	}
	return nil
}

func (s *Server) buildIsolatedCmdEnv(extra ...string) []string {
	cacheBase := filepath.Join(os.TempDir(), "beike-skill-cache")
	if s != nil && s.store != nil {
		cacheBase = filepath.Join(s.store.DataDir(), "skill-cache")
	}
	uvCache := filepath.Join(cacheBase, "uv")
	pipCache := filepath.Join(cacheBase, "pip")
	npmCache := filepath.Join(cacheBase, "npm")
	fakeHome := filepath.Join(cacheBase, "home")
	for _, dir := range []string{uvCache, pipCache, npmCache, fakeHome} {
		_ = os.MkdirAll(dir, 0o755)
	}

	// 采用最小白名单并显式剔除一切敏感环境变量，避免宿主机密钥/数据库凭证泄露给子进程
	entries := make([]string, 0, 24+len(extra))
	indexByKey := make(map[string]int, 24+len(extra))
	setSafe := func(k, v string) {
		k = strings.TrimSpace(k)
		if k == "" || isSensitiveEnvKey(k) {
			return
		}
		kv := k + "=" + v
		if idx, exists := indexByKey[k]; exists {
			entries[idx] = kv
			return
		}
		indexByKey[k] = len(entries)
		entries = append(entries, kv)
	}

	// 1. 基础隔离与工具缓存变量
	setSafe("PATH", buildEnhancedPath())
	setSafe("HOME", fakeHome)
	setSafe("UV_CACHE_DIR", uvCache)
	setSafe("PIP_CACHE_DIR", pipCache)
	setSafe("NPM_CONFIG_CACHE", npmCache)
	setSafe("PYTHONUTF8", "1")
	setSafe("PYTHONDONTWRITEBYTECODE", "1")

	// 2. 按需透传宿主机非敏感系统运行基础变量（不破坏编码、临时目录与证书链；不透传 VIRTUAL_ENV 防止干扰隔离环境）
	for _, k := range []string{
		"TMPDIR",
		"TEMP",
		"TMP",
		"LANG",
		"TZ",
		"TERM",
		"SSL_CERT_FILE",
		"SSL_CERT_DIR",
		"REQUESTS_CA_BUNDLE",
		"NODE_EXTRA_CA_CERTS",
	} {
		if val := os.Getenv(k); val != "" {
			setSafe(k, val)
		}
	}
	for _, item := range os.Environ() {
		k, v, ok := strings.Cut(item, "=")
		if !ok || v == "" {
			continue
		}
		if strings.HasPrefix(strings.ToUpper(k), "LC_") {
			setSafe(k, v)
		}
	}

	// 3. 合入显式按需注入的运行时变量（如 NODE_PATH），同样过滤误传敏感键
	for _, item := range extra {
		k, v, ok := strings.Cut(item, "=")
		if !ok {
			continue
		}
		setSafe(k, v)
	}
	return entries
}

func runToolCmd(ctx context.Context, dir string, env []string, bin string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = env
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	out := buf.String()
	if len(out) > 16000 {
		out = out[len(out)-16000:]
	}
	return strings.TrimSpace(out), err
}

func hasExternalInstallSpecs(tools []model.SkillToolSpec) bool {
	for _, t := range tools {
		if t.Kind == "pip" || t.Kind == "npm" || t.Kind == "bin" {
			return true
		}
	}
	return false
}

func hasExecutableScripts(files []model.SkillFileEntry) bool {
	for _, f := range files {
		low := strings.ToLower(f.Path)
		if strings.HasSuffix(low, ".py") || strings.HasSuffix(low, ".js") || strings.HasSuffix(low, ".mjs") || strings.HasSuffix(low, ".sh") {
			return true
		}
	}
	return false
}

func parseRequirementsTxt(raw string) []string {
	out := []string{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "-") {
			continue
		}
		if idx := strings.Index(line, " #"); idx > 0 {
			line = strings.TrimSpace(line[:idx])
		}
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

func parsePackageJSONDeps(raw string) []string {
	var pkg struct {
		Dependencies map[string]string `json:"dependencies"`
	}
	if json.Unmarshal([]byte(raw), &pkg) != nil || len(pkg.Dependencies) == 0 {
		return nil
	}
	out := make([]string, 0, len(pkg.Dependencies))
	for name, ver := range pkg.Dependencies {
		name = strings.TrimSpace(name)
		ver = strings.TrimSpace(ver)
		if name == "" {
			continue
		}
		if ver != "" && ver != "*" && !strings.ContainsAny(ver, " \t\n") {
			out = append(out, name+"@"+ver)
		} else {
			out = append(out, name)
		}
	}
	return out
}

// discoverSkillSpecs 自动发现并安全校验包内与表单声明的内置工具、Python/NPM 依赖及系统 CLI 工具
func discoverSkillSpecs(
	storageDir string,
	fm parsedSkillFrontmatter,
	manualBuiltins []string,
	manualPip []string,
	manualNpm []string,
	manualBins []string,
) ([]string, []model.SkillToolSpec, error) {
	allowedBuiltins := map[string]bool{
		"search_ai_database":      true,
		"run_skill_script":        true,
		"query_business_snapshot": true,
		"generate_image":          true,
		"generate_video":          true,
	}
	builtinSeen := map[string]bool{}
	builtins := []string{}
	addBuiltin := func(name string) {
		name = strings.TrimSpace(name)
		if allowedBuiltins[name] && !builtinSeen[name] {
			builtinSeen[name] = true
			builtins = append(builtins, name)
		}
	}
	for _, b := range manualBuiltins {
		addBuiltin(b)
	}
	for _, b := range fm.BuiltinTools {
		addBuiltin(b)
	}
	// 默认开启 AI 数据库检索内置工具，方便联动
	if len(builtins) == 0 {
		addBuiltin("search_ai_database")
	}

	reqTools := []model.SkillToolSpec{}
	seenSpec := map[string]bool{}
	addSpec := func(kind, name, source string) error {
		name = strings.TrimSpace(name)
		if name == "" {
			return nil
		}
		if kind == "bin" {
			if !validBinNameRe.MatchString(name) {
				return fmt.Errorf("非法的系统工具命令名称: %s", name)
			}
		} else {
			if !validPkgSpecRe.MatchString(name) {
				return fmt.Errorf("非法的依赖包名格式: %s", name)
			}
		}
		key := kind + ":" + strings.ToLower(name)
		if seenSpec[key] {
			return nil
		}
		seenSpec[key] = true
		reqTools = append(reqTools, model.SkillToolSpec{
			Kind:   kind,
			Name:   name,
			Source: source,
			Status: "installing",
		})
		return nil
	}

	for _, b := range builtins {
		seenSpec["builtin:"+b] = true
		reqTools = append(reqTools, model.SkillToolSpec{
			Kind:   "builtin",
			Name:   b,
			Source: "builtin",
			Status: "ready",
			Detail: "平台内置业务工具",
		})
	}

	for _, p := range fm.PipPackages {
		if err := addSpec("pip", p, "frontmatter"); err != nil {
			return nil, nil, err
		}
	}
	for _, p := range manualPip {
		if err := addSpec("pip", p, "manual"); err != nil {
			return nil, nil, err
		}
	}
	for _, n := range fm.NpmPackages {
		if err := addSpec("npm", n, "frontmatter"); err != nil {
			return nil, nil, err
		}
	}
	for _, n := range manualNpm {
		if err := addSpec("npm", n, "manual"); err != nil {
			return nil, nil, err
		}
	}
	for _, bin := range fm.SystemBins {
		if err := addSpec("bin", bin, "frontmatter"); err != nil {
			return nil, nil, err
		}
	}
	for _, bin := range manualBins {
		if err := addSpec("bin", bin, "manual"); err != nil {
			return nil, nil, err
		}
	}

	if storageDir != "" {
		if reqRaw, err := os.ReadFile(filepath.Join(storageDir, "requirements.txt")); err == nil {
			for _, p := range parseRequirementsTxt(string(reqRaw)) {
				if err := addSpec("pip", p, "requirements.txt"); err != nil {
					return nil, nil, err
				}
			}
		}
		if pkgRaw, err := os.ReadFile(filepath.Join(storageDir, "package.json")); err == nil {
			for _, n := range parsePackageJSONDeps(string(pkgRaw)) {
				if err := addSpec("npm", n, "package.json"); err != nil {
					return nil, nil, err
				}
			}
		}
	}

	return builtins, reqTools, nil
}

func (s *Server) triggerSkillProvisionAsync(skillID int64) {
	go func() {
		_ = s.provisionSkillSync(skillID)
	}()
}

// provisionSkillSync 在 DataDir 隔离目录内自动安装 Python/Node 依赖并探测系统工具
func (s *Server) provisionSkillSync(skillID int64) error {
	val, _ := s.skillProvisionLocks.LoadOrStore(skillID, &sync.Mutex{})
	mu := val.(*sync.Mutex)
	mu.Lock()
	defer mu.Unlock()

	sk, err := s.store.GetCenterSkill(skillID)
	if err != nil || sk == nil {
		return err
	}

	var pipList, npmList, binList []string
	for _, t := range sk.RequiredTools {
		switch t.Kind {
		case "pip":
			pipList = append(pipList, t.Name)
		case "npm":
			npmList = append(npmList, t.Name)
		case "bin":
			binList = append(binList, t.Name)
		}
	}
	needPyVenv := len(pipList) > 0
	for _, f := range sk.Files {
		if strings.HasSuffix(strings.ToLower(f.Path), ".py") {
			needPyVenv = true
			break
		}
	}
	needNode := len(npmList) > 0

	if !needPyVenv && !needNode && len(binList) == 0 {
		_ = s.store.UpdateCenterSkillEnv(skillID, "none", "", "当前技能仅使用提示词与平台内置 Tools，无需安装服务器外部依赖。", sk.RequiredTools)
		return nil
	}

	envDir := filepath.Join(s.store.DataDir(), "skill-envs", fmt.Sprintf("skill-%d", skillID))
	_ = os.MkdirAll(envDir, 0o755)
	_ = s.store.UpdateCenterSkillEnv(skillID, "installing", envDir, "正在服务器隔离目录装配运行环境...", sk.RequiredTools)

	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	cmdEnv := s.buildIsolatedCmdEnv()

	var logBuf strings.Builder
	logBuf.WriteString(fmt.Sprintf("[%s] 开始配置隔离运行环境：%s\n", time.Now().Format("15:04:05"), envDir))

	overallOK := true

	// 1. Python 隔离虚拟环境与 pip 依赖安装
	pyStatus := "ready"
	pyDetail := ""
	if needPyVenv {
		venvDir := filepath.Join(envDir, "venv")
		uvBin := findRuntimeTool("uv")
		pyBin := findRuntimeTool("python3")
		if uvBin == "" && pyBin == "" {
			pyStatus = "failed"
			pyDetail = "服务器未检测到 uv 或 python3"
			overallOK = false
			logBuf.WriteString("[Python] 失败：服务器未安装 uv 或 python3\n")
		} else {
			if uvBin != "" {
				logBuf.WriteString("[Python] 使用 uv 创建独立 venv...\n")
				out, vErr := runToolCmd(ctx, envDir, cmdEnv, uvBin, "venv", "--clear", venvDir)
				if out != "" {
					logBuf.WriteString(out + "\n")
				}
				if vErr != nil {
					pyStatus = "failed"
					pyDetail = "uv venv 创建失败: " + vErr.Error()
					overallOK = false
				}
			} else {
				logBuf.WriteString("[Python] 使用 python3 -m venv 创建独立环境...\n")
				out, vErr := runToolCmd(ctx, envDir, cmdEnv, pyBin, "-m", "venv", "--clear", venvDir)
				if out != "" {
					logBuf.WriteString(out + "\n")
				}
				if vErr != nil {
					pyStatus = "failed"
					pyDetail = "python3 venv 创建失败: " + vErr.Error()
					overallOK = false
				}
			}

			if pyStatus == "ready" && len(pipList) > 0 {
				reqPath := filepath.Join(envDir, "requirements.merged.txt")
				_ = os.WriteFile(reqPath, []byte(strings.Join(pipList, "\n")+"\n"), 0o644)
				venvPython := filepath.Join(venvDir, "bin", "python")
				if uvBin != "" {
					logBuf.WriteString(fmt.Sprintf("[Python] 自动安装依赖 (%s)...\n", strings.Join(pipList, ", ")))
					out, iErr := runToolCmd(ctx, envDir, cmdEnv, uvBin, "pip", "install", "--python", venvPython, "-r", reqPath)
					if out != "" {
						logBuf.WriteString(out + "\n")
					}
					if iErr != nil {
						pyStatus = "failed"
						pyDetail = "uv pip install 失败: " + iErr.Error()
						overallOK = false
					}
				} else {
					venvPip := filepath.Join(venvDir, "bin", "pip")
					out, iErr := runToolCmd(ctx, envDir, cmdEnv, venvPip, "install", "--disable-pip-version-check", "-r", reqPath)
					if out != "" {
						logBuf.WriteString(out + "\n")
					}
					if iErr != nil {
						pyStatus = "failed"
						pyDetail = "pip install 失败: " + iErr.Error()
						overallOK = false
					}
				}
			}
			if pyStatus == "ready" {
				pyDetail = "已安装于隔离 venv"
				logBuf.WriteString("[Python] 隔离环境就绪。\n")
			}
		}
	}

	// 2. Node.js 隔离依赖安装
	npmStatus := "ready"
	npmDetail := ""
	if needNode {
		npmBin := findRuntimeTool("npm")
		if npmBin == "" {
			npmStatus = "failed"
			npmDetail = "服务器未检测到 npm"
			overallOK = false
			logBuf.WriteString("[Node.js] 失败：服务器未安装 npm\n")
		} else {
			nodeDir := filepath.Join(envDir, "node")
			_ = os.MkdirAll(nodeDir, 0o755)
			depsMap := make(map[string]string, len(npmList))
			for _, spec := range npmList {
				name := spec
				ver := "*"
				if idx := strings.LastIndex(spec, "@"); idx > 0 {
					name = spec[:idx]
					ver = spec[idx+1:]
				}
				depsMap[name] = ver
			}
			pkgObj := map[string]any{
				"name":         "skill-env-" + strconv.FormatInt(skillID, 10),
				"private":      true,
				"dependencies": depsMap,
			}
			pkgBytes, _ := json.MarshalIndent(pkgObj, "", "  ")
			_ = os.WriteFile(filepath.Join(nodeDir, "package.json"), pkgBytes, 0o644)
			logBuf.WriteString(fmt.Sprintf("[Node.js] 自动安装 NPM 依赖 (%s)...\n", strings.Join(npmList, ", ")))
			out, nErr := runToolCmd(ctx, nodeDir, cmdEnv, npmBin, "install", "--omit=dev", "--no-audit", "--no-fund", "--ignore-scripts")
			if out != "" {
				logBuf.WriteString(out + "\n")
			}
			if nErr != nil {
				npmStatus = "failed"
				npmDetail = "npm install 失败: " + nErr.Error()
				overallOK = false
			} else {
				npmDetail = "已安装于隔离 node_modules"
				logBuf.WriteString("[Node.js] 隔离依赖就绪。\n")
			}
		}
	}

	// 3. 系统 CLI 工具探针与状态刷新
	updatedTools := make([]model.SkillToolSpec, 0, len(sk.RequiredTools))
	for _, t := range sk.RequiredTools {
		switch t.Kind {
		case "builtin":
			t.Status = "ready"
			t.Detail = "平台内置业务工具"
		case "pip":
			t.Status = pyStatus
			t.Detail = pyDetail
		case "npm":
			t.Status = npmStatus
			t.Detail = npmDetail
		case "bin":
			if p := findRuntimeTool(t.Name); p != "" {
				t.Status = "ready"
				t.Detail = p
				logBuf.WriteString(fmt.Sprintf("[System CLI] %s 已就绪：%s\n", t.Name, p))
			} else {
				t.Status = "missing"
				t.Detail = "服务器未检测到该系统命令，请运维安装：" + t.Name
				overallOK = false
				logBuf.WriteString(fmt.Sprintf("[System CLI] 缺失：%s（需在服务器系统包管理器预装）\n", t.Name))
			}
		}
		updatedTools = append(updatedTools, t)
	}

	finalStatus := "ready"
	if !overallOK {
		finalStatus = "failed"
	}
	return s.store.UpdateCenterSkillEnv(skillID, finalStatus, envDir, logBuf.String(), updatedTools)
}

func (s *Server) handleProvisionSkill(w http.ResponseWriter, r *http.Request) {
	claims := getClaims(r)
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	sk, err := s.store.GetCenterSkill(id)
	if err != nil || sk == nil {
		writeErr(w, http.StatusNotFound, "Skill 不存在")
		return
	}
	if ok, reason := canManageScopedItem(claims, sk.ScopeType, sk.ProjectKeys); !ok {
		writeErr(w, http.StatusForbidden, reason)
		return
	}
	if claims == nil || claims.Role != "admin" {
		hasScripts := hasExecutableSkillFiles(sk.Files) || s.skillStorageDirHasExecutableScripts(*sk)
		if needAdmin, reason := requiresAdminForSkillPayload(*sk, hasScripts); needAdmin {
			writeErr(w, http.StatusForbidden, reason)
			return
		}
	}
	if err := s.provisionSkillSync(id); err != nil {
		writeErr(w, http.StatusInternalServerError, "自动配置服务器环境失败: "+err.Error())
		return
	}
	updated, _ := s.store.GetCenterSkill(id)
	writeOK(w, updated)
}

type runtimeToolProbe struct {
	Name      string `json:"name"`
	Available bool   `json:"available"`
	Version   string `json:"version"`
	Path      string `json:"path"`
}

func probeBinVersion(name string, versionArg string) runtimeToolProbe {
	p := findRuntimeTool(name)
	if p == "" {
		return runtimeToolProbe{Name: name, Available: false}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, _ := runToolCmd(ctx, "", []string{"PATH=" + buildEnhancedPath()}, p, versionArg)
	firstLine := strings.Split(out, "\n")[0]
	return runtimeToolProbe{
		Name:      name,
		Available: true,
		Version:   strings.TrimSpace(firstLine),
		Path:      p,
	}
}

func (s *Server) findActiveLLMGateway() (endpoint string, apiKey string, modelName string, sourceName string) {
	// 1. 优先从 API 中心「外部模型接入」的活跃站点池选取（默认优先 gpt-6.2-sol / deepseek-v4.1-flash-1017）
	if sites, err := s.store.ListAiProviderSites(true); err == nil {
		for _, site := range sites {
			if !site.Enabled || strings.TrimSpace(site.APIKey) == "" {
				continue
			}
			base := strings.TrimRight(strings.TrimSpace(site.BaseURL), "/")
			lowerBase := strings.ToLower(base)
			if strings.Contains(lowerBase, "sandai.cn") || strings.Contains(lowerBase, "sand.ai") || strings.Contains(lowerBase, "minimaxi.com") {
				continue
			}
			ep := base
			if strings.Contains(lowerBase, "volces.com") {
				if !strings.HasSuffix(lowerBase, "/api/v3") {
					ep = base + "/api/v3"
				}
			} else if strings.Contains(lowerBase, "dashscope") {
				if !strings.HasSuffix(lowerBase, "/compatible-mode/v1") {
					ep = base + "/compatible-mode/v1"
				}
			} else if !strings.HasSuffix(lowerBase, "/v1") {
				ep = base + "/v1"
			}
			mName := "glm-5.3-flash"
			if len(site.SupportedModels) > 0 {
				for _, pref := range []string{"glm-5.3-flash", "gpt-6.2-sol", "claude-haiku-5-5", "gemini-4-hydrogen", "deepseek-v4.1-flash-1017"} {
					for _, sm := range site.SupportedModels {
						if strings.EqualFold(sm, pref) {
							mName = sm
							return ep, strings.TrimSpace(site.APIKey), mName, "API网关 · " + site.Name
						}
					}
				}
			}
			return ep, strings.TrimSpace(site.APIKey), mName, "API网关 · " + site.Name
		}
	}

	keys, err := s.store.ListTechApiKeys()
	if err == nil {
		for _, k := range keys {
			if !k.Enabled {
				continue
			}
			if k.Channel == "AIGC大模型中台" && strings.TrimSpace(k.AppSecret) != "" {
				ep := strings.TrimSpace(k.Endpoint)
				if ep == "" {
					ep = "https://api.openai.com/v1"
				}
				mName := "gpt-6.2-sol"
				if strings.TrimSpace(k.ExtraConfig) != "" {
					var extra map[string]any
					if json.Unmarshal([]byte(k.ExtraConfig), &extra) == nil {
						if mv, ok := extra["model"].(string); ok && strings.TrimSpace(mv) != "" {
							mName = strings.TrimSpace(mv)
						}
					} else if !strings.HasPrefix(strings.TrimSpace(k.ExtraConfig), "{") {
						mName = strings.TrimSpace(k.ExtraConfig)
					}
				}
				return strings.TrimRight(ep, "/"), strings.TrimSpace(k.AppSecret), mName, k.Name
			}
		}
	}
	if envKey := strings.TrimSpace(os.Getenv("OPENAI_API_KEY")); envKey != "" {
		ep := strings.TrimSpace(os.Getenv("OPENAI_BASE_URL"))
		if ep == "" {
			ep = "https://api.openai.com/v1"
		}
		mName := strings.TrimSpace(os.Getenv("OPENAI_MODEL"))
		if mName == "" {
			mName = "gpt-6.2-sol"
		}
		return strings.TrimRight(ep, "/"), envKey, mName, "环境变量 OPENAI_API_KEY"
	}
	return "", "", "", ""
}

func (s *Server) handleGetAiRuntimeInfo(w http.ResponseWriter, _ *http.Request) {
	_, apiKey, modelName, sourceName := s.findActiveLLMGateway()
	tools := []runtimeToolProbe{
		probeBinVersion("uv", "--version"),
		probeBinVersion("python3", "--version"),
		probeBinVersion("node", "--version"),
		probeBinVersion("npm", "--version"),
		probeBinVersion("ffmpeg", "-version"),
	}
	writeOK(w, map[string]any{
		"os":            runtime.GOOS,
		"arch":          runtime.GOARCH,
		"envRoot":       filepath.Join(s.store.DataDir(), "skill-envs"),
		"tools":         tools,
		"llmConfigured": apiKey != "",
		"llmSource":     sourceName,
		"llmModel":      modelName,
	})
}
